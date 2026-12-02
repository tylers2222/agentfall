BINARY  := bin/agentfall
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: all build build-linux deploy deploy-arch web web-deps dev-api dev-web seed test clean

all: build

## build: build the frontend and embed it into a single Go binary
build: web
	go build -ldflags "-X main.version=$(VERSION)" -o $(BINARY) ./cmd/agentfall
	ln -sf agentfall bin/obs

## build-linux: static Linux binary, no cgo (ARCH=arm64 or amd64; deploy detects it)
ARCH ?= arm64
build-linux: web
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) go build -ldflags "-X main.version=$(VERSION)" -o bin/agentfall-linux-$(ARCH) ./cmd/agentfall

## deploy: install or upgrade agentfall as a systemd user service on Linux
##   make deploy HOST=user@server SERVE_ARGS="-addr 127.0.0.1:8080"  (over ssh)
##   make deploy VM=<machine>     SERVE_ARGS="..."                    (OrbStack)
##   HOST or VM is required. The target's architecture comes from uname.
##   Linking the binary into /usr/local/bin as `obs` (so systemd units and
##   minimal PATHs find it) needs passwordless sudo there; without it that
##   step is skipped with a note, and obs is still in ~/.local/bin.
SERVE_ARGS ?= -addr 127.0.0.1:8080
# RSH runs one shell command line on the target.
ifdef HOST
RSH = ssh $(HOST)
else ifdef VM
RSH = orb -m $(VM) bash -c
endif
deploy:
	@test -n "$(RSH)" || { echo "set HOST=user@server (ssh) or VM=<machine> (OrbStack)"; exit 2; }
	$(MAKE) deploy-arch ARCH=$$($(RSH) 'uname -m' | sed 's/aarch64/arm64/; s/x86_64/amd64/')

deploy-arch: build-linux
	@test -n "$(RSH)" || { echo "set HOST=user@server (ssh) or VM=<machine> (OrbStack)"; exit 2; }
	@case "$(ARCH)" in arm64|amd64) ;; *) echo "unsupported architecture: $(ARCH)"; exit 1;; esac
	sed 's|@SERVE_ARGS@|$(SERVE_ARGS)|' deploy/agentfall.service.in > bin/agentfall.service
	@# Stream files through cat so they are owned by the remote user (orb push writes them as root).
	$(RSH) 'mkdir -p ~/.local/bin ~/.local/share/agentfall ~/.config/systemd/user && cat > ~/.local/bin/agentfall.new && chmod 755 ~/.local/bin/agentfall.new' < bin/agentfall-linux-$(ARCH)
	$(RSH) 'cat > ~/.config/systemd/user/agentfall.service.new && mv -f ~/.config/systemd/user/agentfall.service.new ~/.config/systemd/user/agentfall.service' < bin/agentfall.service
	@# obs is the same binary; /usr/local/bin is on every PATH, including systemd units'.
	$(RSH) 'mv -f ~/.local/bin/agentfall.new ~/.local/bin/agentfall && ln -sfn agentfall ~/.local/bin/obs && { sudo -n ln -sfn $$HOME/.local/bin/agentfall /usr/local/bin/obs 2>/dev/null || echo "note: no passwordless sudo; to put obs on every PATH, run there: sudo ln -sfn $$HOME/.local/bin/agentfall /usr/local/bin/obs"; }'
	$(RSH) 'systemctl --user daemon-reload && systemctl --user enable agentfall.service && systemctl --user restart agentfall.service && systemctl --user --no-pager status agentfall.service | head -5'

web-deps:
	cd web && npm install

web: web-deps
	cd web && npm run build

## dev-api: run the Go server (frontend served by Vite in dev)
dev-api:
	@mkdir -p web/dist && touch web/dist/.keep
	go run ./cmd/agentfall

## dev-web: run the Vite dev server (proxies /api to :8080)
dev-web:
	cd web && npm run dev

## seed: send the sample agent run to a running binary over OTLP/HTTP JSON
OTLP_ENDPOINT ?= http://localhost:4318
seed:
	curl -sS -X POST $(OTLP_ENDPOINT)/v1/traces -H 'Content-Type: application/json' --data-binary @testdata/agent-run.otlp.json
	@echo

test:
	go test -race ./...

clean:
	rm -rf bin web/dist
