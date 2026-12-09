package lease

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrNotFound is returned by Object.Read when the object does not exist.
var ErrNotFound = errors.New("lease object does not exist")

// ErrChanged is returned by Object.Write when the object is no longer at the generation it was
// read at: someone else wrote it in between.
var ErrChanged = errors.New("lease object changed since it was read")

const (
	defaultStorageURL = "https://storage.googleapis.com"
	// The metadata server of Cloud Run (and any Google Cloud machine) hands out tokens for the
	// instance's service account.
	defaultTokenURL = "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token" //nolint:gosec // G101: an address, not a credential

	requestTimeout = 5 * time.Second
	// maxObjectBytes bounds what is read of the lease object, which is a few hundred bytes.
	maxObjectBytes = 16 << 10
	// tokenSlack renews the access token this long before it expires.
	tokenSlack = time.Minute
)

// Object is one Cloud Storage object, read and written through the JSON API. Every write carries
// the generation the object was read at (ifGenerationMatch), so it fails with ErrChanged instead
// of overwriting a change it has not seen. That makes the lease safe without any other lock.
type Object struct {
	Bucket string
	Name   string
	// StorageURL and TokenURL default to Google's; tests point them at a fake.
	StorageURL string
	TokenURL   string
	Client     *http.Client

	mu           sync.Mutex
	token        string
	tokenExpires time.Time
}

// NewObject returns the lease object for a gs://bucket/path replica: gs://bucket/path.lease,
// next to the replica rather than in it, so Litestream never lists or deletes it.
func NewObject(replicaURL string) (*Object, error) {
	parsed, err := url.Parse(replicaURL)
	if err != nil {
		return nil, fmt.Errorf("replica url: %w", err)
	}
	if parsed.Scheme != "gs" || parsed.Host == "" {
		return nil, fmt.Errorf("the replica lease needs a gs://bucket/path replica, got %q", replicaURL)
	}
	prefix := strings.Trim(parsed.Path, "/")
	if prefix == "" {
		prefix = "replica"
	}
	return &Object{
		Bucket:     parsed.Host,
		Name:       prefix + ".lease",
		StorageURL: defaultStorageURL,
		TokenURL:   defaultTokenURL,
		Client:     &http.Client{Timeout: requestTimeout},
	}, nil
}

// String is the object's gs:// address, for logs.
func (o *Object) String() string {
	return "gs://" + o.Bucket + "/" + o.Name
}

// Read returns the object's content and generation, or ErrNotFound.
func (o *Object) Read(ctx context.Context) ([]byte, int64, error) {
	address := fmt.Sprintf("%s/storage/v1/b/%s/o/%s?alt=media",
		o.StorageURL, url.PathEscape(o.Bucket), url.PathEscape(o.Name))
	resp, err := o.do(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxObjectBytes))
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, 0, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("read %s: %s: %s", o, resp.Status, strings.TrimSpace(string(body)))
	}
	generation, err := strconv.ParseInt(resp.Header.Get("X-Goog-Generation"), 10, 64)
	if err != nil {
		return nil, 0, fmt.Errorf("read %s: no generation in the answer", o)
	}
	return body, generation, nil
}

// Write replaces the object if it is still at ifGeneration (0: if it does not exist) and
// returns the new generation, or ErrChanged.
func (o *Object) Write(ctx context.Context, body []byte, ifGeneration int64) (int64, error) {
	query := url.Values{}
	query.Set("uploadType", "media")
	query.Set("name", o.Name)
	query.Set("ifGenerationMatch", strconv.FormatInt(ifGeneration, 10))
	address := fmt.Sprintf("%s/upload/storage/v1/b/%s/o?%s", o.StorageURL, url.PathEscape(o.Bucket), query.Encode())
	resp, err := o.do(ctx, http.MethodPost, address, body)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxObjectBytes))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode == http.StatusPreconditionFailed {
		return 0, ErrChanged
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("write %s: %s: %s", o, resp.Status, strings.TrimSpace(string(answer)))
	}
	var written struct {
		Generation string `json:"generation"`
	}
	err = json.Unmarshal(answer, &written)
	if err != nil {
		return 0, fmt.Errorf("write %s: %w", o, err)
	}
	generation, err := strconv.ParseInt(written.Generation, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("write %s: no generation in the answer", o)
	}
	return generation, nil
}

func (o *Object) do(ctx context.Context, method, address string, body []byte) (*http.Response, error) {
	token, err := o.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return o.Client.Do(req)
}

type tokenAnswer struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
}

// accessToken returns a token for the instance's service account from the metadata server,
// reusing it until shortly before it expires.
func (o *Object) accessToken(ctx context.Context) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.token != "" && time.Now().Before(o.tokenExpires) {
		return o.token, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.TokenURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := o.Client.Do(req)
	if err != nil {
		return "", fmt.Errorf("get an access token from the metadata server: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("get an access token from the metadata server: %s", resp.Status)
	}
	var answer tokenAnswer
	err = json.NewDecoder(io.LimitReader(resp.Body, maxObjectBytes)).Decode(&answer)
	if err != nil {
		return "", fmt.Errorf("get an access token from the metadata server: %w", err)
	}
	if answer.AccessToken == "" {
		return "", errors.New("get an access token from the metadata server: empty token")
	}
	lifetime := time.Duration(answer.ExpiresIn) * time.Second
	o.token = answer.AccessToken
	o.tokenExpires = time.Now().Add(lifetime - tokenSlack)
	return o.token, nil
}
