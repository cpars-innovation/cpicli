package graphfetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cpars-innovation/cpicli/pkg/cpi"
)

// The gateway's HTTP side, shared with the skills of the gateway
// (internal/skillfetch): the origin the token may go to, and one bounded
// GET with it.

// GatewayOrigin returns the origin (scheme, host and port) of the cpictl
// gateway URL: requests with the gateway token go there only. Plain http
// only for localhost.
func GatewayOrigin(gateway string) (*url.URL, error) {
	if strings.TrimSpace(gateway) == "" {
		return nil, errors.New("no cpictl gateway set (gateway, --gateway)")
	}
	scheme, host, port, _ := cpi.ParseGateway(gateway)
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if host == "" {
		return nil, fmt.Errorf("gateway %q has no host", gateway)
	}
	if scheme != "https" && !(scheme == "http" && loopback(host)) {
		return nil, errors.New("the gateway must use https:// (plain http only for localhost)")
	}
	return &url.URL{Scheme: scheme, Host: net.JoinHostPort(host, strconv.Itoa(port))}, nil
}

// StatusError is an answer other than 200 (and 304 to a conditional GET).
// ErrorCode is the gateway's error code from a JSON body ({"code": ...}
// or {"error": {"code": ...}}), when it sent one.
type StatusError struct {
	Code      int
	ErrorCode string
}

func (e *StatusError) Error() string { return fmt.Sprintf("HTTP %d", e.Code) }

// Request is a GET to the gateway.
type Request struct {
	URL *url.URL
	// ETag, when set, makes the request conditional (If-None-Match).
	ETag string
	// Headers limits the wait for the response headers; the whole request
	// has up to requestTimeout (60 s).
	Headers time.Duration
	// Limit is the largest body accepted.
	Limit int64
	// Token returns the gateway token ("" sends none).
	Token  func(ctx context.Context) (string, error)
	Client *http.Client
	Accept string
}

// Get makes the request. A redirect is never followed (it could lead the
// token elsewhere). A nil body with no error is a 304.
func Get(ctx context.Context, r Request) (_ string, _ []byte, err error) {
	ctx, cancelAll := context.WithTimeoutCause(ctx, requestTimeout,
		fmt.Errorf("no complete answer within %s", requestTimeout))
	defer cancelAll()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = context.Cause(ctx)
		}
	}()
	var timer *time.Timer
	if r.Headers > 0 && r.Headers < requestTimeout {
		timer = time.AfterFunc(r.Headers, func() { cancel(fmt.Errorf("no answer within %s", r.Headers)) })
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL.String(), nil)
	if err != nil {
		return "", nil, err
	}
	if r.Accept != "" {
		req.Header.Set("Accept", r.Accept)
	}
	if r.ETag != "" {
		req.Header.Set("If-None-Match", r.ETag)
	}
	if r.Token != nil {
		tok, err := r.Token(ctx)
		if err != nil {
			return "", nil, fmt.Errorf("gateway token: %w", err)
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	client := r.Client
	if client == nil {
		client = &http.Client{}
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if timer != nil {
		timer.Stop() // the headers are in: the body has the rest of requestTimeout
	}
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified && r.ETag != "":
		return r.ETag, nil, nil
	case resp.StatusCode != http.StatusOK:
		head, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", nil, &StatusError{Code: resp.StatusCode, ErrorCode: errorCode(head)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, r.Limit+1))
	if err != nil {
		return "", nil, err
	}
	if int64(len(body)) > r.Limit {
		return "", nil, fmt.Errorf("larger than %d bytes", r.Limit)
	}
	return resp.Header.Get("ETag"), body, nil
}

// errorCode reads the code of a gateway error body; "" for anything else.
func errorCode(body []byte) string {
	var e struct {
		Code  string          `json:"code"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	if e.Code != "" {
		return e.Code
	}
	var inner struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(e.Error, &inner) == nil {
		return inner.Code
	}
	return ""
}

// PrivateDir creates dir for the current user only, and refuses one that
// is a link or belongs to another user; one writable by others is made
// private.
func PrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("cache %s is not a folder (a symbolic link?)", dir)
	}
	if ownedByOther(info) {
		return fmt.Errorf("cache %s belongs to another user", dir)
	}
	if info.Mode().Perm()&0o022 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("cache %s is writable by others: %w", dir, err)
		}
	}
	return nil
}

// ReadRegular reads a regular file without following a link (see
// readRegular).
func ReadRegular(path string) ([]byte, os.FileInfo, error) { return readRegular(path) }

// WriteFile replaces path atomically.
func WriteFile(path string, data []byte) error { return writeFile(path, data) }
