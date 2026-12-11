// Package server is the plugin's HTTP API. virtdock proxies
// /api/plugins/maintenance/* here, with the signed-in user in a header.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/virtdock/maintenance/internal/rollout"
	"github.com/virtdock/maintenance/internal/updates"
	"github.com/virtdock/maintenance/internal/vd"
)

const (
	secretHeader = "X-Virtdock-Plugin-Secret" // #nosec G101 -- a header name, not a credential
	userHeader   = "X-Virtdock-User"
)

type User struct {
	ID    string `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
	Role  string `json:"role"`
}

func (u User) display() string {
	if u.Name != "" {
		return u.Name
	}
	return u.Login
}

var rank = map[string]int{"viewer": 1, "operator": 2, "admin": 3}

type Server struct {
	vd      *vd.Client
	upd     *updates.Service
	runs    *rollout.Manager
	secret  string
	version string

	// CheckEvery is how often all nodes are checked for updates.
	CheckEvery time.Duration

	mu        sync.Mutex
	lastCheck time.Time
	checking  bool
}

func New(c *vd.Client, upd *updates.Service, runs *rollout.Manager, secret, version string) *Server {
	return &Server{vd: c, upd: upd, runs: runs, secret: secret, version: version, CheckEvery: 6 * time.Hour}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.version})
	})
	mux.HandleFunc("GET /overview", s.need("viewer", s.overview))
	mux.HandleFunc("GET /nodes/{id}", s.need("viewer", s.nodeUpdates))
	mux.HandleFunc("POST /check", s.need("admin", s.check))
	mux.HandleFunc("POST /plan", s.need("admin", s.plan))
	mux.HandleFunc("GET /runs", s.need("viewer", func(w http.ResponseWriter, _ *http.Request, _ User) {
		writeJSON(w, http.StatusOK, s.runs.List())
	}))
	mux.HandleFunc("POST /runs", s.need("admin", s.start))
	mux.HandleFunc("GET /runs/{id}", s.need("viewer", func(w http.ResponseWriter, r *http.Request, _ User) {
		run, ok := s.runs.Get(r.PathValue("id"))
		if !ok {
			writeError(w, http.StatusNotFound, errors.New("no such run"))
			return
		}
		writeJSON(w, http.StatusOK, run)
	}))
	mux.HandleFunc("POST /runs/{id}/{action}", s.need("admin", func(w http.ResponseWriter, r *http.Request, u User) {
		run, err := s.runs.Action(r.PathValue("id"), r.PathValue("action"), u.display())
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
		slog.Info("run action", "run", run.ID, "action", r.PathValue("action"), "user", u.Login)
		writeJSON(w, http.StatusOK, run)
	}))
	return s.verify(mux)
}

// verify only lets requests from virtdock through.
func (s *Server) verify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.secret == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get(secretHeader)), []byte(s.secret)) != 1 {
			writeError(w, http.StatusForbidden, errors.New("requests must come through virtdock"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) need(role string, h func(http.ResponseWriter, *http.Request, User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var u User
		b, err := base64.RawURLEncoding.DecodeString(r.Header.Get(userHeader))
		if err == nil {
			err = json.Unmarshal(b, &u)
		}
		if err != nil || u.ID == "" {
			writeError(w, http.StatusUnauthorized, errors.New("not signed in"))
			return
		}
		if rank[u.Role] < rank[role] {
			writeError(w, http.StatusForbidden, errors.New("this needs the "+role+" role"))
			return
		}
		h(w, r, u)
	}
}

// NodeView is a node with its update state, for the overview.
type NodeView struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Status      string          `json:"status"`
	Mock        bool            `json:"mock,omitempty"`
	Supported   bool            `json:"supported"`
	Uptime      float64         `json:"uptime,omitempty"`
	MemTotal    uint64          `json:"memTotal"`
	MemAssigned uint64          `json:"memAssigned"`
	Running     int             `json:"running"`
	VMs         int             `json:"vms"`
	Updates     *updates.Result `json:"updates,omitempty"`
	Busy        bool            `json:"busy,omitempty"`
}

type Overview struct {
	Nodes     []NodeView    `json:"nodes"`
	Active    *rollout.Run  `json:"active,omitempty"`
	Recent    []rollout.Run `json:"recent"`
	LastCheck time.Time     `json:"lastCheck,omitzero"`
	NextCheck time.Time     `json:"nextCheck,omitzero"`
	Checking  bool          `json:"checking,omitempty"`
}

func (s *Server) nodeViews(ctx context.Context) ([]NodeView, error) {
	nodes, err := s.vd.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]NodeView, 0, len(nodes))
	for _, n := range nodes {
		v := NodeView{ID: n.ID, Name: n.Name, Status: n.Status, Mock: n.Mock(), Supported: n.Mock() || n.Capabilities.Exec,
			Uptime: n.Uptime, MemTotal: n.MemTotal(), MemAssigned: n.Domains.MemAssigned, Running: n.Domains.Running,
			VMs: n.Domains.Total, Busy: s.runs.Busy(n.ID)}
		if r, ok := s.upd.Get(n.ID); ok {
			v.Updates = &r
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request, _ User) {
	nodes, err := s.nodeViews(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	o := Overview{Nodes: nodes, Recent: []rollout.Run{}}
	if a, ok := s.runs.ActiveRun(); ok {
		o.Active = &a
	}
	for _, run := range s.runs.List() {
		if run.Active() {
			continue
		}
		if len(o.Recent) == 5 {
			break
		}
		o.Recent = append(o.Recent, run)
	}
	s.mu.Lock()
	o.LastCheck, o.Checking = s.lastCheck, s.checking
	if !s.lastCheck.IsZero() {
		o.NextCheck = s.lastCheck.Add(s.CheckEvery)
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) nodeUpdates(w http.ResponseWriter, r *http.Request, _ User) {
	views, err := s.nodeViews(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	for _, v := range views {
		if v.ID == r.PathValue("id") {
			writeJSON(w, http.StatusOK, v)
			return
		}
	}
	writeError(w, http.StatusNotFound, errors.New("no such node"))
}

func (s *Server) check(w http.ResponseWriter, r *http.Request, u User) {
	var req struct {
		Nodes []string `json:"nodes"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	slog.Info("update check", "user", u.Login, "nodes", req.Nodes)
	if err := s.CheckNodes(req.Nodes, true); err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// CheckNodes checks the given nodes (all when empty) in the background. With
// mark it waits a moment, so an overview fetched right after shows the checks.
func (s *Server) CheckNodes(ids []string, mark bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	nodes, err := s.vd.Nodes(ctx)
	cancel()
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	keep := map[string]bool{}
	var todo []vd.Node
	for _, n := range nodes {
		keep[n.ID] = true
		if (len(ids) == 0 || want[n.ID]) && n.Status == "online" && (n.Mock() || n.Capabilities.Exec) && !s.runs.Busy(n.ID) {
			todo = append(todo, n)
		}
	}
	s.upd.Forget(keep)
	if len(ids) == 0 {
		s.mu.Lock()
		s.checking, s.lastCheck = true, time.Now()
		s.mu.Unlock()
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, n := range todo {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel()
			if _, err := s.upd.Check(ctx, n.ID, n.Mock()); err != nil {
				slog.Warn("update check failed", "node", n.Name, "err", err)
			}
		}()
	}
	go func() {
		wg.Wait()
		if len(ids) == 0 {
			s.mu.Lock()
			s.checking = false
			s.mu.Unlock()
		}
	}()
	// Give the checks a moment to register, so the reply's overview shows them.
	if mark {
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

// Loop checks all nodes now and then.
func (s *Server) Loop(ctx context.Context) {
	t := time.NewTimer(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := s.CheckNodes(nil, false); err != nil {
			slog.Warn("scheduled update check", "err", err)
			t.Reset(time.Minute)
			continue
		}
		t.Reset(s.CheckEvery)
	}
}

func (s *Server) plan(w http.ResponseWriter, r *http.Request, _ User) {
	var req rollout.PlanRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	run, err := rollout.Plan(r.Context(), s.vd, s.upd, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) start(w http.ResponseWriter, r *http.Request, u User) {
	var req rollout.PlanRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	run, err := s.runs.Start(r.Context(), req, u.display())
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	slog.Info("maintenance started", "run", run.ID, "user", u.Login, "nodes", req.Nodes)
	writeJSON(w, http.StatusAccepted, run)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}
