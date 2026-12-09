VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# The demo's data runs from a year before to a year after this moment. Every build gets a new
# value, so Docker never reuses a database seeded for an earlier release.
SEEDED_AT := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

.PHONY: run verify test lint format build docker docker-demo tracker web embed-web dev-web dev dev-reset demo deploy deploy-check deploy-server deploy-web publish-web deploy-demo

run:
	go run ./apps/server/cmd/analytics serve

# scripts/verify.sh is the quality gate; CI runs the same file. Tools: `mise install`, packages: `bun install`.
verify:
	./scripts/verify.sh

test:
	./scripts/verify.sh go tracker web

lint:
	./scripts/verify.sh lint
	cd apps/server && golangci-lint run

format:
	bun run format

# A self-contained binary: the dashboard is built and embedded first (needs Bun).
build: embed-web
	CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$(VERSION)" -o bin/analytics ./apps/server/cmd/analytics

docker:
	docker build -f deploy/docker/Dockerfile --build-arg VERSION=$(VERSION) -t analytics-mlz-no:local .

# The public demo's image: the server with a database seeded during the build, a year back and a
# year ahead of now. `docker run -p 8080:8080 -e PUBLIC_URL=http://localhost:8080 analytics-mlz-no:demo`
docker-demo:
	docker build -f deploy/docker/Dockerfile --target demo --build-arg VERSION=$(VERSION) --build-arg SEEDED_AT=$(SEEDED_AT) -t analytics-mlz-no:demo .

# Rebuild the embedded tracking script after changing apps/tracker/src.
tracker:
	cd apps/tracker && bun run build

# Dashboard dev server on :5173 (proxies /api to `make run` on :8080).
dev-web:
	cd apps/web && bun run dev

# ---------------------------------------------------------------- local test environment

# API on 127.0.0.1:8080, dashboard on http://localhost:5173 and a demo site on
# http://localhost:8081, with seeded data and one-click sign-in. Ctrl+C stops all three.
dev:
	@./scripts/dev.sh

# Start over with fresh synthetic data on the next `make dev`.
dev-reset:
	rm -f data/dev.db data/dev.db-wal data/dev.db-shm

# The public demo on http://demo.localhost:8082: read-only, no sign-in, two made-up sites,
# seeded fresh into data/demo.db each time with a year of traffic ahead, and opened immutable.
demo:
	@./scripts/demo.sh

# Production build of the dashboard into apps/web/dist. SITE_URL is the address the page
# is served at, which link previews need for their picture. LANDING_PAGE=1 shows the landing page
# at /; the Go server can also turn it on at runtime.
SITE_URL ?=
LANDING_PAGE ?=
web:
	cd apps/web && bun install --frozen-lockfile --silent
	cd apps/web && SITE_URL=$(SITE_URL) LANDING_PAGE=$(LANDING_PAGE) bun run build

# Copy the dashboard build into the server package, so the next `go build` embeds it.
WEB_EMBED = apps/server/internal/web/static
embed-web: web
	find $(WEB_EMBED) -mindepth 1 ! -name .gitkeep -delete
	cp -R apps/web/dist/. $(WEB_EMBED)/

# ---------------------------------------------------------------- production (see deploy/gcp/terraform)

PROJECT ?=
REGION  ?= europe-north1
SERVICE ?= analytics
# The public demo's Cloud Run service; empty skips it (deploy/gcp/terraform/main/demo.tf).
DEMO_SERVICE ?=
BACKUP_JOB ?= $(SERVICE)-backup
# Any change in the working tree counts, untracked files included: a build must match a commit,
# or say that it does not. (Git-ignored files such as terraform.tfvars do not count.)
DIRTY   := $(shell test -z "$$(git status --porcelain)" || echo -dirty)
IMAGE   ?= $(REGION)-docker.pkg.dev/$(PROJECT)/analytics/server:$(shell git rev-parse --short HEAD)$(DIRTY)
DEMO_IMAGE ?= $(REGION)-docker.pkg.dev/$(PROJECT)/analytics-demo/demo:$(shell git rev-parse --short HEAD)$(DIRTY)

# Server first, then the dashboard: a new dashboard must never go live before the API it needs.
# The demo comes last, so a failure there never holds back production. The check runs once
# here; SKIP_CHECK=1 stops the sub-makes from repeating it.
deploy: deploy-check
	$(MAKE) deploy-server SKIP_CHECK=1
	$(MAKE) deploy-web SKIP_CHECK=1
	@if [ -n "$(DEMO_SERVICE)" ]; then $(MAKE) deploy-demo SKIP_CHECK=1; fi

# Refuses to deploy anything that is not a pushed commit on main, unless FORCE=1. Runs the
# quality gate first, so what reaches production is what CI would have passed.
deploy-check:
	@test -n "$(PROJECT)" || { echo "error: set PROJECT to your Google Cloud project id, e.g. make deploy PROJECT=my-project"; exit 1; }
ifneq ($(SKIP_CHECK),1)
ifneq ($(FORCE),1)
	@test -z "$(DIRTY)" || { echo "error: uncommitted changes (FORCE=1 to deploy anyway)"; exit 1; }
	@test "$$(git rev-parse --abbrev-ref HEAD)" = main || { echo "error: not on main (FORCE=1 to deploy anyway)"; exit 1; }
	@git fetch -q origin main || { echo "error: could not fetch origin/main to compare (offline? FORCE=1 to deploy anyway)"; exit 1; }
	@test "$$(git rev-parse HEAD)" = "$$(git rev-parse origin/main)" || { echo "error: HEAD is not origin/main; push or pull first (FORCE=1 to deploy anyway)"; exit 1; }
endif
	./scripts/verify.sh lint go tracker web
endif

# Build for Cloud Run (amd64), push to Artifact Registry and roll out a new revision.
# One-time setup: gcloud auth configure-docker $(REGION)-docker.pkg.dev
deploy-server: deploy-check
	docker buildx build --platform linux/amd64 --build-arg VERSION=$(VERSION) -f deploy/docker/Dockerfile -t $(IMAGE) --push .
	gcloud run deploy $(SERVICE) --image $(IMAGE) --region $(REGION) --project $(PROJECT) --quiet
	gcloud run jobs update $(BACKUP_JOB) --image $(IMAGE) --region $(REGION) --project $(PROJECT) --quiet

# Build the dashboard and publish it to Firebase Hosting (rewrites /api/** to Cloud Run).
# SERVICE and REGION are also hard-coded in apps/web/firebase.json; change both.
deploy-web: deploy-check web
	$(MAKE) publish-web SKIP_CHECK=1

# Publish apps/web/dist as it is. The Deploy workflow builds it in a job without credentials
# and runs only this with them. firebase-tools comes from bun.lock, never a fresh download.
FIREBASE = $(CURDIR)/node_modules/.bin/firebase
publish-web: deploy-check
	@test -s apps/web/dist/index.html || { echo "error: no dashboard build in apps/web/dist; run make web first"; exit 1; }
	@test -x $(FIREBASE) || { echo "error: firebase-tools is not installed; run bun install"; exit 1; }
	cd apps/web && $(FIREBASE) deploy --only hosting --project $(PROJECT) --non-interactive

# The public demo: an image seeded with fresh data for this release, rolled out to its own
# service. It has no state, so a new revision simply replaces the old one.
deploy-demo: deploy-check
	@test -n "$(DEMO_SERVICE)" || { echo "error: set DEMO_SERVICE to the demo's Cloud Run service, e.g. analytics-demo"; exit 1; }
	docker buildx build --platform linux/amd64 --target demo --build-arg VERSION=$(VERSION) --build-arg SEEDED_AT=$(SEEDED_AT) -f deploy/docker/Dockerfile -t $(DEMO_IMAGE) --push .
	gcloud run deploy $(DEMO_SERVICE) --image $(DEMO_IMAGE) --region $(REGION) --project $(PROJECT) --quiet
