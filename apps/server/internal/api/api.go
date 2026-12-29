// Package api implements the authenticated dashboard API: sites and statistics.
package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/auth"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/httpx"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

// queryTimeout bounds a single statistics request. The HTTP write timeout does not cancel
// the request context, so without this a slow query would keep running after the client gave up.
const queryTimeout = 10 * time.Second

// replicaWait is how long a change waits for the replica before it is answered. The change is
// committed either way; past this Litestream's own interval replicates it.
const replicaWait = 2 * time.Second

// Replica replicates the database (package replica).
type Replica interface {
	Sync(ctx context.Context) error
}

// API serves the dashboard endpoints. All routes must be wrapped with auth.
//
// Every signed-in user can read and change every site: the dashboard is single-tenant,
// meant for one person or one team that trusts each other. Changes are logged with the user.
//
// With Replica set, a change is answered only once it is in the replica (or after replicaWait).
// On Cloud Run the instance has CPU only while a request is open, and an instance that kept
// unreplicated writes could later overwrite the replica of the instance that replaced it.
type API struct {
	Store   *store.Store
	Replica Replica
	Log     *slog.Logger
	Now     func() time.Time
}

// Register adds the routes to mux, wrapping each with protect, which must authenticate the
// user and reject cross-origin requests (CSRF).
func (a *API) Register(mux *http.ServeMux, protect func(http.Handler) http.Handler) {
	handle := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, protect(handler))
	}

	handle("GET /api/sites", a.listSites)
	handle("POST /api/sites", a.createSite)
	handle("GET /api/sites/{id}", a.getSite)
	handle("PATCH /api/sites/{id}", a.updateSite)
	handle("DELETE /api/sites/{id}", a.deleteSite)
	handle("GET /api/sites/{id}/stats", a.timed(a.stats))
	handle("GET /api/sites/{id}/breakdown", a.timed(a.breakdown))
	handle("GET /api/sites/{id}/heatmap", a.timed(a.heatmap))
	handle("GET /api/sites/{id}/realtime", a.timed(a.realtime))
	handle("GET /api/sites/{id}/export", a.timed(a.export))
	handle("POST /api/sites/{id}/purge", a.purge)

	handle("GET /api/sites/{id}/goals", a.listGoals)
	handle("POST /api/sites/{id}/goals", a.createGoal)
	handle("DELETE /api/sites/{id}/goals/{goalId}", a.deleteGoal)
	handle("GET /api/sites/{id}/goals/stats", a.timed(a.goalStats))
}

// timed cancels the handler's queries after queryTimeout.
func (a *API) timed(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
		defer cancel()
		handler(w, r.WithContext(ctx))
	}
}

type siteJSON struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Domain    string    `json:"domain"`
	CreatedAt time.Time `json:"created_at"`
	// The oldest and newest stored events, null until the first one arrives. The
	// dashboard shows onboarding instead of empty charts while first_event_at is null.
	FirstEventAt *time.Time `json:"first_event_at"`
	LastEventAt  *time.Time `json:"last_event_at"`
}

func toJSON(site store.Site, activity store.Activity) siteJSON {
	out := siteJSON{
		ID:        site.ID,
		Name:      site.Name,
		Domain:    site.Domain,
		CreatedAt: site.CreatedAt,
	}
	if !activity.FirstEvent.IsZero() {
		out.FirstEventAt = &activity.FirstEvent
		out.LastEventAt = &activity.LastEvent
	}
	return out
}

// withActivity is toJSON for a response that includes the site's event span.
func (a *API) withActivity(ctx context.Context, site store.Site) (siteJSON, error) {
	activity, err := a.Store.SiteActivity(ctx, site.ID)
	return toJSON(site, activity), err
}

type siteRequest struct {
	Name   string `json:"name"`
	Domain string `json:"domain"`
}

type siteUpdateRequest struct {
	Name   *string `json:"name"`
	Domain *string `json:"domain"`
}

func (a *API) listSites(w http.ResponseWriter, r *http.Request) {
	sites, err := a.Store.ListSites(r.Context())
	if err != nil {
		a.internal(w, "list sites", err)
		return
	}
	activityBySite, err := a.Store.AllSiteActivity(r.Context())
	if err != nil {
		a.internal(w, "list sites", err)
		return
	}

	out := make([]siteJSON, 0, len(sites))
	for _, site := range sites {
		out = append(out, toJSON(site, activityBySite[site.ID]))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *API) createSite(w http.ResponseWriter, r *http.Request) {
	var req siteRequest
	err := httpx.ReadJSON(w, r, &req)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid request")
		return
	}

	site, err := a.Store.CreateSite(r.Context(), req.Name, req.Domain)
	if a.siteError(w, err) {
		return
	}
	a.waitForReplica(r.Context())
	a.audit(r, "site created", "site", site.ID, "domain", site.Domain)
	httpx.WriteJSON(w, http.StatusCreated, toJSON(site, store.Activity{}))
}

func (a *API) getSite(w http.ResponseWriter, r *http.Request) {
	site, ok := a.site(w, r)
	if !ok {
		return
	}
	out, err := a.withActivity(r.Context(), site)
	if err != nil {
		a.internal(w, "get site", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// updateSite changes only the fields that are present.
func (a *API) updateSite(w http.ResponseWriter, r *http.Request) {
	var req siteUpdateRequest
	err := httpx.ReadJSON(w, r, &req)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid request")
		return
	}

	update := store.SiteUpdate{Name: req.Name, Domain: req.Domain}
	site, err := a.Store.UpdateSite(r.Context(), r.PathValue("id"), update)
	if a.siteError(w, err) {
		return
	}
	a.waitForReplica(r.Context())
	a.audit(r, "site updated", "site", site.ID, "domain", site.Domain)

	// The update is stored; failing to read the event span must not report it as failed.
	out, err := a.withActivity(r.Context(), site)
	if err != nil {
		a.Log.Error("read site activity", "site", site.ID, "err", err)
		out = toJSON(site, store.Activity{})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *API) deleteSite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// A closed tab must not leave a site with half its events.
	err := a.Store.DeleteSite(context.WithoutCancel(r.Context()), id)
	if a.siteError(w, err) {
		return
	}
	a.waitForReplica(r.Context())
	a.audit(r, "site deleted", "site", id)
	w.WriteHeader(http.StatusNoContent)
}

type purgeRequest struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Path string    `json:"path"`
}

// purge deletes a site's events in [from, to), optionally for one path. It is how spam is
// removed on hosts without a shell (Cloud Run); `analytics events purge` does the same locally.
func (a *API) purge(w http.ResponseWriter, r *http.Request) {
	site, ok := a.site(w, r)
	if !ok {
		return
	}
	var req purgeRequest
	err := httpx.ReadJSON(w, r, &req)
	validRange := !req.From.IsZero() && req.From.Before(req.To)
	if err != nil || !validRange {
		httpx.Error(w, http.StatusBadRequest, "from and to (RFC 3339) are required, and from must be before to")
		return
	}

	filter := store.PurgeFilter{
		SiteID: site.ID,
		From:   req.From,
		To:     req.To,
		Path:   req.Path,
	}
	deleted, err := a.Store.PurgeEvents(r.Context(), filter)
	if err != nil {
		a.internal(w, "purge events", err)
		return
	}
	a.waitForReplica(r.Context())
	a.audit(r, "purged events", "site", site.ID, "from", req.From, "to", req.To, "path", req.Path, "deleted", deleted)
	httpx.WriteJSON(w, http.StatusOK, map[string]int64{"deleted": deleted})
}

// waitForReplica returns once the change is in the replica, or after replicaWait. The replica
// package logs failures; the change is stored, so it is answered as done either way.
func (a *API) waitForReplica(ctx context.Context) {
	if a.Replica == nil {
		return
	}
	// Not cancelled when the client hangs up: on Cloud Run the instance can lose its CPU once
	// the request ends, before the change is replicated.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), replicaWait)
	defer cancel()
	_ = a.Replica.Sync(ctx)
}

func (a *API) audit(r *http.Request, msg string, attrs ...any) {
	user, _ := auth.UserFrom(r.Context())
	userAndAttrs := append([]any{"user", user.Login}, attrs...)
	a.Log.Info(msg, userAndAttrs...)
}

// site loads the {id} path site, writing 404 if missing.
func (a *API) site(w http.ResponseWriter, r *http.Request) (store.Site, bool) {
	site, err := a.Store.GetSite(r.Context(), r.PathValue("id"))
	if a.siteError(w, err) {
		return store.Site{}, false
	}
	return site, true
}

// siteError maps store errors to responses. It returns true if a response was written.
func (a *API) siteError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "site not found")
	case errors.Is(err, store.ErrDomainTaken):
		httpx.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrDomainRequired), errors.Is(err, store.ErrDomainInvalid):
		httpx.Error(w, http.StatusBadRequest, err.Error())
	default:
		a.internal(w, "site", err)
	}
	return true
}

func (a *API) internal(w http.ResponseWriter, op string, err error) {
	a.Log.Error(op, "err", err)
	httpx.Error(w, http.StatusInternalServerError, "internal error")
}

func (a *API) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}
