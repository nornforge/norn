# CLAUDE.md

Host side of the Norn relay controller: a Go library for the serial protocol, a CLI that talks to the
firmware over USB serial, a REST server in front of it, and a REST client. The firmware lives in the
separate `firmware` repo (`github.com/nornforge/firmware`), which imports `pkg/norn` from here.

## Layout

- `pkg/norn/` – the serial protocol: framing, `Command`, `Response`, command types. Imported by the firmware,
  so it must keep building with TinyGo: standard library only, nothing that needs an OS. Its tests must run
  with TinyGo too, so they don't use testify (it panics under TinyGo); `require_test.go` provides the checks.
- `cmd/cli/` – `norn`, the CLI talking to the device over a serial port (`on`, `off`, `get`, `boot`, `version`,
  `list`, `server`)
- `cmd/client/` – `norn-client`, the CLI talking to a running `norn server` over REST
- `server/` – the REST server (`/api/v1/relay/{index}/value`, `/api/v2/info`, `/api/v2/channels[/{index}]`); tags in `tags.go`, writing them in `write.go` and `tagfile.go`
- `version/` – program version, injected at build time
- `schema/` – JSON schema of the server configuration file (`--config`); `server/schema_test.go` keeps it in sync
  with the Go structs
- `doc/architecture/` – design documents; diagrams as Graphviz `.dot` with the rendered `.svg` next to them
- `scripts/systemd/` – unit file shipped in the release archive
- `.goreleaser.yml` – release build (linux amd64/arm64, both binaries)
- `.devcontainer/` – dev container (Go, GoReleaser pinned in `postCreateCommand.sh`)

## Commands

```sh
make all            # build norn and norn-client
go test ./...       # tests
tinygo test ./pkg/norn                               # pkg/norn tests with TinyGo, as the firmware builds it
tinygo test -c -o /tmp/n.elf -target=pico ./pkg/norn # build pkg/norn for the Pico
golangci-lint run   # lint (ships with the dev container image)
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./... # known vulnerabilities, as in CI
make diagrams       # render doc/*/diagrams/*.dot to SVG; commit both
```

The version is injected via `-ldflags "-X github.com/nornforge/norn/version.VersionInput=<version>"`.

## Conventions

- The dev container (`.devcontainer/devcontainer.json`) and the workflows (`.github/workflows/*.yml`) each
  name a Go version. They may differ for a while, but aim for the same one: when bumping Go in one place,
  check the other.
- The release toolchain is pinned to a Go patch release in `go.yml` and `release.yml`; change both together.
  Dependabot does not update it: when `govulncheck` reports the standard library, bump it and release.
- TinyGo (dev container and the `tinygo` job in `go.yml`) uses the same version as the firmware repository;
  bump it together with the firmware.
- A change to the protocol in `pkg/norn` affects the firmware. Add new command types at the end, never
  renumber existing ones, and update the firmware repo to the new norn release afterwards.
- A connected Pico shows up as `/dev/ttyACM0` inside the dev container; access needs `sudo`
  (e.g. `sudo ./norn version`).
- Commit messages follow Conventional Commits (`feat:`, `fix:`, `ci:` …); the release changelog is generated from them.
