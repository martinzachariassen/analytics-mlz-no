// Package lease makes sure only one server writes the database and its Litestream replica at a
// time. Two writers, even for a few seconds, lose the events one of them stored and leave the
// replica with overlapping files. Cloud Run runs two during every deploy (the new revision starts
// while the old one still serves) and sometimes on a burst of cold starts.
//
// The lease is a small object next to the replica in Cloud Storage. It is taken and renewed with
// conditional writes, so two instances can never both hold it. An instance takes it before it
// restores the database, renews it while it runs, writes nothing without it, and releases it
// only after its last change is in the replica. An instance of a newer revision asks the holder
// to hand over; any other instance waits until the lease is released or has expired.
package lease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/httpx"
)

// ErrLost means another instance holds the lease now. Nothing may be written any more.
var ErrLost = errors.New("the replica lease is held by another instance")

// ErrHandover means an instance of a newer revision asked for the lease. The holder should stop,
// sync and release it.
var ErrHandover = errors.New("a newer revision asked for the replica lease")

// ErrNotHeld means the lease is not held, or too close to expiring to start a write.
var ErrNotHeld = errors.New("the replica lease is not held")

const (
	// ttl is how long a written lease lasts. A holder that dies without releasing blocks the
	// next instance this long, plus takeoverGrace.
	ttl = 30 * time.Second
	// renewBelow renews the lease once less than this is left.
	renewBelow = 20 * time.Second
	// writeMargin is the least time that must be left on the lease to start a write. A write
	// started just inside it is answered and replicated long before anyone else can take over.
	writeMargin = 10 * time.Second
	// takeoverGrace is waited past an expired lease before taking it, for clocks that differ.
	takeoverGrace = 5 * time.Second
	// reservation keeps a lease released for a handover free for the newer revision only, so an
	// instance of the old revision cannot take it back first. It lapses if the newer one died.
	reservation = 20 * time.Second

	checkInterval  = 2 * time.Second
	acquireRetry   = time.Second
	waitingLogEach = 10 * time.Second
	maxWriteTries  = 3
	// maxAdoptTries spans a few seconds of Cloud Storage errors, well inside the lease that
	// `analytics lease acquire` left.
	maxAdoptTries = 5
)

// record is the lease object's content.
type record struct {
	// Owner is the holder's random id; empty once the lease is released.
	Owner string `json:"owner"`
	// Revision names the holder's Cloud Run revision, for people reading the object.
	Revision string `json:"revision,omitempty"`
	// Rank orders revisions; see RevisionRank.
	Rank    int       `json:"rank"`
	Expires time.Time `json:"expires"`
	// HandoverRank is the rank of a newer revision that asked for the lease.
	HandoverRank int `json:"handover_rank,omitempty"`
	// ReservedUntil keeps a lease released for a handover for HandoverRank until then.
	ReservedUntil time.Time `json:"reserved_until,omitzero"`
}

// Identity is who takes the lease.
type Identity struct {
	// Owner is random and unique to the instance.
	Owner string
	// Revision is the Cloud Run revision (K_REVISION).
	Revision string
	// Rank is RevisionRank of the revision.
	Rank int
}

// RevisionRank is the number in a Cloud Run revision name, which grows with every deploy:
// analytics-00042-xyz of service analytics is 42. It is 0 when there is none, such as outside
// Cloud Run, and an instance of rank 0 never asks for a handover.
func RevisionRank(service, revision string) int {
	if service == "" {
		return 0
	}
	rest, ok := strings.CutPrefix(revision, service)
	if !ok {
		return 0
	}
	rest = strings.TrimLeft(rest, "-.")
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	rank, err := strconv.Atoi(rest[:end])
	if err != nil {
		return 0
	}
	return rank
}

type state int32

const (
	notHeld state = iota
	held
	handingOver
	lost
	released
)

// Lease is this instance's claim on the replica.
type Lease struct {
	Object   *Object
	Identity Identity
	Log      *slog.Logger
	// Now and Sleep are the clock; tests replace them.
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error

	// mu serializes reads and writes of the object; the atomics let Hold answer without it.
	mu         sync.Mutex
	generation int64
	state      atomic.Int32
	// writableUntil is the lease's expiry minus writeMargin, in Unix nanoseconds.
	writableUntil atomic.Int64
	failing       bool
}

func (l *Lease) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func (l *Lease) sleep(ctx context.Context, d time.Duration) error {
	if l.Sleep != nil {
		return l.Sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (l *Lease) current() state {
	return state(l.state.Load())
}

func (l *Lease) setState(s state) {
	l.state.Store(int32(s))
}

func (l *Lease) setExpires(expires time.Time) {
	l.writableUntil.Store(expires.Add(-writeMargin).UnixNano())
}

// Lost reports whether another instance took the lease.
func (l *Lease) Lost() bool {
	return l.current() == lost
}

// Acquire waits until it holds the lease, asking an older revision's holder to hand over.
func (l *Lease) Acquire(ctx context.Context) error {
	var lastLog time.Time
	asked := false
	failing := false
	for {
		holder, err := l.tryAcquire(ctx)
		if err == nil && holder == nil {
			l.Log.Info("replica lease taken", "lease", l.Object.String(), "revision", l.Identity.Revision)
			return nil
		}
		switch {
		case err != nil:
			if !failing {
				l.Log.Warn("replica lease: could not read or take it; retrying", "lease", l.Object.String(), "err", err)
			}
		case l.askedForHandover(*holder) && !asked:
			asked = true
			l.Log.Info("replica lease: asked the instance holding it to hand over",
				"holder_revision", holder.Revision, "expires", holder.Expires)
		case l.now().Sub(lastLog) >= waitingLogEach:
			lastLog = l.now()
			l.Log.Info("replica lease: waiting for another instance to release it",
				"holder_revision", holder.Revision, "expires", holder.Expires)
		}
		failing = err != nil
		err = l.sleep(ctx, acquireRetry)
		if err != nil {
			return err
		}
	}
}

func (l *Lease) askedForHandover(holder record) bool {
	return l.Identity.Rank > 0 && holder.HandoverRank == l.Identity.Rank
}

// tryAcquire takes the lease if it is free and returns nil, or returns who holds it.
func (l *Lease) tryAcquire(ctx context.Context) (*record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	current, generation, err := l.read(ctx)
	if errors.Is(err, ErrNotFound) {
		return l.take(ctx, record{}, 0)
	}
	if err != nil {
		return nil, err
	}
	if l.free(current) {
		return l.take(ctx, current, generation)
	}
	if l.mayAskForHandover(current) {
		current.HandoverRank = l.Identity.Rank
		_, err = l.write(ctx, current, generation)
		if errors.Is(err, ErrChanged) {
			err = nil // read again on the next try
		}
	}
	return &current, err
}

// free reports whether this instance may take the lease as it is.
func (l *Lease) free(current record) bool {
	// Our own record means our take was stored but its answer was lost. Owner is unique to the
	// instance, and take writes only if nobody has written since this read.
	if current.Owner != "" && current.Owner == l.Identity.Owner {
		return true
	}
	now := l.now()
	if current.Owner == "" {
		reservedForNewer := current.HandoverRank > l.Identity.Rank && now.Before(current.ReservedUntil)
		return !reservedForNewer
	}
	return now.After(current.Expires.Add(takeoverGrace))
}

func (l *Lease) mayAskForHandover(current record) bool {
	return current.Owner != "" && l.Identity.Rank > current.Rank && l.Identity.Rank > current.HandoverRank
}

// take writes a new lease over current, at generation. It returns the record that stays when
// someone else wrote first.
func (l *Lease) take(ctx context.Context, current record, generation int64) (*record, error) {
	expires := l.now().Add(ttl)
	mine := record{
		Owner:    l.Identity.Owner,
		Revision: l.Identity.Revision,
		Rank:     l.Identity.Rank,
		Expires:  expires,
	}
	written, err := l.write(ctx, mine, generation)
	if errors.Is(err, ErrChanged) {
		return &current, nil
	}
	if err != nil {
		return nil, err
	}
	l.generation = written
	l.setExpires(expires)
	l.setState(held)
	return nil, nil
}

// Adopt takes over a lease that `analytics lease acquire` took for the same owner, and renews it.
// It returns ErrLost when the lease is someone else's by now, and ErrHandover when a newer
// revision already asked for it.
func (l *Lease) Adopt(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.setState(held)
	var err error
	for range maxAdoptTries {
		err = l.refresh(ctx, ttl)
		if err == nil || errors.Is(err, ErrLost) || errors.Is(err, ErrHandover) {
			return err
		}
		l.Log.Warn("replica lease: could not renew it; retrying", "lease", l.Object.String(), "err", err)
		sleepErr := l.sleep(ctx, acquireRetry)
		if sleepErr != nil {
			return sleepErr
		}
	}
	return err
}

// Hold returns nil when a write may start now: the lease is held, with at least writeMargin
// left. Close to expiring, it renews the lease first.
func (l *Lease) Hold(ctx context.Context) error {
	if l.writable() {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.writable() {
		return nil
	}
	switch l.current() {
	case held:
		err := l.refresh(ctx, renewBelow)
		l.report(err)
	case handingOver:
		// Not renewed: the newer revision is waiting for it. Writes go on while time is left.
	case notHeld, lost, released:
		return ErrNotHeld
	}
	if l.writable() {
		return nil
	}
	return ErrNotHeld
}

func (l *Lease) writable() bool {
	s := l.current()
	if s != held && s != handingOver {
		return false
	}
	return l.now().UnixNano() < l.writableUntil.Load()
}

// Watch renews the lease until ctx is done (nil), another instance took it (ErrLost), or a newer
// revision asked for it (ErrHandover).
func (l *Lease) Watch(ctx context.Context) error {
	for {
		_ = l.sleep(ctx, checkInterval)
		if isDone(ctx) {
			return nil
		}
		l.mu.Lock()
		err := l.refresh(ctx, renewBelow)
		l.report(err)
		l.mu.Unlock()
		if errors.Is(err, ErrLost) || errors.Is(err, ErrHandover) {
			return err
		}
	}
}

func isDone(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	default:
		return false
	}
}

// refresh reads the lease and renews it when less than below is left. Call with mu held.
func (l *Lease) refresh(ctx context.Context, below time.Duration) error {
	for range maxWriteTries {
		current, generation, err := l.read(ctx)
		if errors.Is(err, ErrNotFound) {
			l.setState(lost)
			return ErrLost
		}
		if err != nil {
			return err
		}
		if current.Owner != l.Identity.Owner {
			l.setState(lost)
			return ErrLost
		}
		l.generation = generation
		l.setExpires(current.Expires)
		if current.HandoverRank > current.Rank {
			l.setState(handingOver)
			return ErrHandover
		}
		if current.Expires.Sub(l.now()) >= below {
			return nil
		}

		current.Expires = l.now().Add(ttl)
		written, err := l.write(ctx, current, generation)
		if errors.Is(err, ErrChanged) {
			continue
		}
		if err != nil {
			return err
		}
		l.generation = written
		l.setExpires(current.Expires)
		return nil
	}
	return fmt.Errorf("renew: %w", ErrChanged)
}

// report logs when renewing starts failing and when it works again, not on every try. ErrLost
// and ErrHandover are logged by whoever acts on them.
func (l *Lease) report(err error) {
	transient := err != nil && !errors.Is(err, ErrLost) && !errors.Is(err, ErrHandover)
	switch {
	case transient && !l.failing:
		l.Log.Warn("replica lease: renewing failed; writes stop if it cannot be renewed in time", "err", err)
	case !transient && l.failing:
		l.Log.Info("replica lease: renewing works again")
	}
	l.failing = transient
}

// Release gives the lease up. Call it only once everything this instance wrote is in the
// replica: the next holder restores from it straight away. After a handover request the lease
// stays reserved for the newer revision for a while.
func (l *Lease) Release(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.current() == lost || l.current() == released {
		return nil
	}
	for range maxWriteTries {
		current, generation, err := l.read(ctx)
		if errors.Is(err, ErrNotFound) {
			l.setState(released)
			return nil
		}
		if err != nil {
			return err
		}
		if current.Owner != l.Identity.Owner {
			l.setState(lost)
			return nil
		}
		now := l.now()
		free := record{Revision: current.Revision, Rank: current.Rank, Expires: now}
		if current.HandoverRank > current.Rank {
			free.HandoverRank = current.HandoverRank
			free.ReservedUntil = now.Add(reservation)
		}
		_, err = l.write(ctx, free, generation)
		if errors.Is(err, ErrChanged) {
			continue
		}
		if err != nil {
			return err
		}
		l.setState(released)
		return nil
	}
	return fmt.Errorf("release: %w", ErrChanged)
}

// Guard answers 503 instead of passing a request on when the lease cannot be held: nearly every
// request may write (an event, a salt, a session). The health check always passes, so Cloud Run
// does not restart an instance that is only waiting to renew.
func (l *Lease) Guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		err := l.Hold(r.Context())
		if err != nil {
			w.Header().Set("Retry-After", "5")
			httpx.Error(w, http.StatusServiceUnavailable, "temporarily unavailable")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (l *Lease) read(ctx context.Context) (record, int64, error) {
	body, generation, err := l.Object.Read(ctx)
	if err != nil {
		return record{}, 0, err
	}
	var current record
	err = json.Unmarshal(body, &current)
	if err != nil {
		return record{}, 0, fmt.Errorf("read %s: %w", l.Object, err)
	}
	return current, generation, nil
}

func (l *Lease) write(ctx context.Context, r record, ifGeneration int64) (int64, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return 0, err
	}
	return l.Object.Write(ctx, body, ifGeneration)
}
