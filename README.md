# Updates & maintenance for virtdock

A [virtdock](https://github.com/virtdock/virtdock) plugin that keeps your
nodes patched without taking your VMs down:

- **See what's pending.** Every node is checked for OS updates (apt or dnf)
  every 6 hours, or when you press *Check now*. Security fixes and nodes that
  need a reboot stand out.
- **Rolling maintenance.** Select some nodes and press *Maintain*. One node at
  a time, the plugin:
  1. live-migrates its running VMs to the node with the most free memory
     (copying disks when they aren't on shared storage), or shuts them down
     if you prefer,
  2. installs the updates (all, or security only),
  3. reboots the node when needed (or always, or never),
  4. waits until virtdock sees it online again,
  5. starts the VMs it shut down and migrates the moved VMs back.
- **Stay in control.** Follow each step live, read the package manager's
  output, pause after each node, and retry, skip or abort a failed step.
  Runs survive restarts of virtdock and continue where they stopped.

It adds a **Maintenance** page, an **Updates** tab on each node and an
**Updates** widget on the dashboard.

## Install

In virtdock, open **Settings → Plugins → Add plugin** and pick *Updates &
maintenance*. To update it, select it in the list and press **Update**.

Everyone can see the update status; checking for updates and running
maintenance need the admin role.

## Prepare the nodes

The plugin runs the package manager and the reboot over virtdock's SSH
connection, as the node's SSH user. That user needs root, or passwordless
sudo for these commands. Put this in `/etc/sudoers.d/virtdock-maintenance`
(run `visudo -cf` on the file to check it), replacing `virtdock` with the SSH user:

Debian / Ubuntu:

```
virtdock ALL=(root) NOPASSWD:SETENV: /usr/bin/apt-get, /usr/bin/systemctl reboot
```

`SETENV` lets the plugin set `DEBIAN_FRONTEND=noninteractive`, so no
package asks questions halfway through. Changed configuration files keep
your version (`--force-confold`).

Fedora / RHEL / Rocky / Alma:

```
virtdock ALL=(root) NOPASSWD: /usr/bin/dnf, /usr/bin/systemctl reboot
```

Without sudo the plugin can still show pending updates (possibly a bit out
of date, since it can't refresh the package lists), and the node card says
what's missing.

For live migration the nodes must be set up as described in virtdock's
[migration guide](https://github.com/virtdock/virtdock/blob/main/docs/migration.md):
same CPU family (or a common CPU model), the networks the VMs use on every
node, and either shared storage or room to copy the disks.

### Demo nodes

virtdock's `mock://` demo nodes get simulated updates and reboots, so you
can try the whole flow without touching a real host.

## How a run picks targets

For each running VM the plugin asks virtdock which migration works
(`migrate-plan`). It picks the online node with the most free memory,
preferring nodes that are not maintained later in the same run, so VMs don't
move twice. You can change the target per VM, or choose to shut a VM down
or leave it, in the second step of the wizard. VMs that can't be migrated
(for example a missing network on every other node) block the start until
you choose something else for them.

Only one run can be active at a time. Nodes in a run are not checked by the
scheduled checks until they are done.

## Where runs are kept

Runs (the last 30 finished ones and the active one) are kept in virtdock's
database, through its storage API for plugins, so they're the same
whichever virtdock instance runs the plugin (with several instances, only
the leader does, and the leader can change). The first start on such a
virtdock imports the run files in `runs/` of the plugin's data directory
(`VIRTDOCK_PLUGIN_DATA`) and renames them to `*.json.imported`.

With an older virtdock, which has no storage API, runs stay in those files.

## Develop

You need Go and Node.js.

```sh
make dev         # builds bin/maintenance_<os>_<arch> and ui/dist/index.js
make test        # go vet, go test -race, svelte-check
make package     # dist/maintenance_<version>_linux_{amd64,arm64}.tar.gz + checksums.txt
make precheck    # every check before you push: format, lint, tests, packaging, security scans
make update-deps # update Go modules and npm packages (MAJOR=1 for npm majors), then test
make help        # all targets
```

Point virtdock at your checkout in its config, and it loads the plugin
straight from there (no install needed; restart virtdock after rebuilding
the backend, reload the page after rebuilding the UI):

```yaml
plugins:
  dev:
    - /path/to/maintenance
```

Layout:

| Path | What |
| --- | --- |
| `plugin.json` | Manifest: id, version, backend command, UI entry points |
| `cmd/maintenance` | Backend entry point, started by virtdock |
| `internal/vd` | Client for virtdock's API |
| `internal/updates` | apt/dnf checks and installs, plus the simulator for demo nodes |
| `internal/rollout` | Planning and running maintenance |
| `internal/kv` | Where runs are kept: virtdock's storage API, or files |
| `internal/server` | HTTP API that virtdock proxies under `/api/plugins/maintenance/` |
| `ui/` | Svelte 5 UI, built into one ES module |

## Release

Push a tag (`v0.2.0`) or create a release with that tag in GitHub's UI. The
tag is the version: the release workflow writes it into `plugin.json`, builds
the packages, attaches them to the release and then bumps `plugin.json` on
`main` to match, so there's no need to edit it by hand first. virtdock offers
the update on its plugin page. If a run fails, fix the cause and start the
release workflow by hand (Actions → release → Run workflow) with the tag.

## License

Apache 2.0, see [LICENSE](LICENSE).
