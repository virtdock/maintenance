// Package vd is a small client for virtdock's API, as a plugin uses it:
// with the token virtdock passes in VIRTDOCK_API_TOKEN.
package vd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Client struct {
	base  string
	token string
	http  *http.Client
}

func New(base, token string) *Client {
	return &Client{base: base, token: token, http: &http.Client{Timeout: 2*time.Hour + time.Minute}}
}

// Node is the part of virtdock's node summary the plugin uses.
type Node struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Status   string    `json:"status"` // online, connecting, offline, error
	Error    string    `json:"error,omitempty"`
	Since    time.Time `json:"since"`
	Uptime   float64   `json:"uptime"`
	Endpoint struct {
		Kind string `json:"kind"` // ssh, local, tcp, mock
		Host string `json:"host"`
	} `json:"endpoint"`
	Info *struct {
		Hostname    string `json:"hostname"`
		CPUs        int    `json:"cpus"`
		MemoryBytes uint64 `json:"memoryBytes"`
	} `json:"info"`
	Latest *struct {
		MemTotal uint64 `json:"memTotal"`
		MemUsed  uint64 `json:"memUsed"`
	} `json:"latest"`
	Domains struct {
		Total       int    `json:"total"`
		Running     int    `json:"running"`
		MemAssigned uint64 `json:"memAssigned"`
	} `json:"domains"`
	Capabilities struct {
		Exec bool `json:"exec"`
	} `json:"capabilities"`
}

// Mock reports whether the node is one of virtdock's simulated demo nodes.
func (n Node) Mock() bool { return n.Endpoint.Kind == "mock" }

// MemTotal is the node's memory in bytes.
func (n Node) MemTotal() uint64 {
	if n.Latest != nil && n.Latest.MemTotal > 0 {
		return n.Latest.MemTotal
	}
	if n.Info != nil {
		return n.Info.MemoryBytes
	}
	return 0
}

type Domain struct {
	Name        string `json:"name"`
	State       string `json:"state"` // running, paused, shutoff, crashed…
	VCPUs       int    `json:"vcpus"`
	MemoryBytes uint64 `json:"memoryBytes"`
	Autostart   bool   `json:"autostart"`
	Persistent  bool   `json:"persistent"`
}

type Job struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Status string `json:"status"` // running, done, failed
	Error  string `json:"error,omitempty"`
	Done   int64  `json:"done,omitempty"`
	Total  int64  `json:"total,omitempty"`
}

type MigratePlan struct {
	Suggested string `json:"suggested"`
	Disks     []struct {
		Target     string `json:"target"`
		Device     string `json:"device"`
		Path       string `json:"path"`
		Shared     bool   `json:"shared"`
		Allocation uint64 `json:"allocation"`
	} `json:"disks"`
	Issues []struct {
		Level string `json:"level"` // error, warn
		Msg   string `json:"msg"`
	} `json:"issues"`
}

type MigrateRequest struct {
	Target         string `json:"target"`
	Live           bool   `json:"live"`
	Persistent     bool   `json:"persistent"`
	UndefineSource bool   `json:"undefineSource"`
	CopyStorage    string `json:"copyStorage,omitempty"`
}

// Error is an error answer from virtdock.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// IsNotFound reports whether err is a 404 from virtdock.
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Requested-With", "virtdock-plugin")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) != nil || e.Error == "" {
			e.Error = resp.Status
		}
		return &Error{Status: resp.StatusCode, Msg: e.Error}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func esc(s string) string { return url.PathEscape(s) }

func (c *Client) Nodes(ctx context.Context) ([]Node, error) {
	var out []Node
	return out, c.do(ctx, http.MethodGet, "/api/nodes", nil, &out)
}

func (c *Client) Node(ctx context.Context, id string) (Node, error) {
	var out Node
	return out, c.do(ctx, http.MethodGet, "/api/nodes/"+esc(id), nil, &out)
}

func (c *Client) Domains(ctx context.Context, node string) ([]Domain, error) {
	var out []Domain
	return out, c.do(ctx, http.MethodGet, "/api/nodes/"+esc(node)+"/domains", nil, &out)
}

// DomainAction runs start, shutdown, forceoff… on a VM.
func (c *Client) DomainAction(ctx context.Context, node, dom, action string) error {
	return c.do(ctx, http.MethodPost, "/api/nodes/"+esc(node)+"/domains/"+esc(dom)+"/"+esc(action), struct{}{}, nil)
}

func (c *Client) MigratePlan(ctx context.Context, node, dom, target string) (MigratePlan, error) {
	var out MigratePlan
	return out, c.do(ctx, http.MethodGet, "/api/nodes/"+esc(node)+"/domains/"+esc(dom)+"/migrate-plan?target="+url.QueryEscape(target), nil, &out)
}

// PlacementRule keeps VMs on different nodes (virtdock 0.0.15 and later).
type PlacementRule struct {
	Name   string   `json:"name"`
	VMs    []string `json:"vms"`
	Strict bool     `json:"strict"`
	// Where each VM is now: the node running it, or holding it shut off.
	Where []struct {
		VM   string `json:"vm"`
		Node string `json:"node,omitempty"`
	} `json:"where"`
}

// Placement returns virtdock's placement rules; none from a virtdock that
// doesn't have them yet.
func (c *Client) Placement(ctx context.Context) ([]PlacementRule, error) {
	var out []PlacementRule
	err := c.do(ctx, http.MethodGet, "/api/placement", nil, &out)
	if IsNotFound(err) {
		return nil, nil
	}
	return out, err
}

func (c *Client) Migrate(ctx context.Context, node, dom string, req MigrateRequest) (Job, error) {
	var out Job
	return out, c.do(ctx, http.MethodPost, "/api/nodes/"+esc(node)+"/domains/"+esc(dom)+"/migrate", req, &out)
}

func (c *Client) Jobs(ctx context.Context) ([]Job, error) {
	var out []Job
	return out, c.do(ctx, http.MethodGet, "/api/jobs", nil, &out)
}

func (c *Client) CancelJob(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/api/jobs/"+esc(id)+"/cancel", struct{}{}, nil)
}

// WaitJob polls until a job finishes, and returns its error if it failed.
func (c *Client) WaitJob(ctx context.Context, id string, progress func(Job)) error {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		jobs, err := c.Jobs(ctx)
		if err == nil {
			for _, j := range jobs {
				if j.ID != id {
					continue
				}
				if progress != nil {
					progress(j)
				}
				switch j.Status {
				case "done":
					return nil
				case "failed":
					return errors.New(j.Error)
				}
			}
		}
		select {
		case <-ctx.Done():
			_ = c.CancelJob(context.Background(), id)
			return ctx.Err()
		case <-t.C:
		}
	}
}

// Power reboots (or powers off) a node.
func (c *Client) Power(ctx context.Context, node, action string) error {
	return c.do(ctx, http.MethodPost, "/api/nodes/"+esc(node)+"/power", map[string]string{"action": action}, nil)
}

// Exec runs a shell command on a node as virtdock's SSH user. The output is
// standard output; err is set when the command failed or couldn't run.
func (c *Client) Exec(ctx context.Context, node, cmd string, timeout time.Duration) (string, error) {
	var out struct {
		Output string `json:"output"`
		Error  string `json:"error"`
	}
	err := c.do(ctx, http.MethodPost, "/api/nodes/"+esc(node)+"/exec",
		map[string]any{"command": cmd, "timeoutSeconds": int(timeout.Seconds())}, &out)
	if err != nil {
		return "", err
	}
	if out.Error != "" {
		return out.Output, fmt.Errorf("%s", out.Error)
	}
	return out.Output, nil
}
