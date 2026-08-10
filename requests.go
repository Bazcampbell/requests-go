package goreq

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"os"
	"strings"
	"time"
)

var DefaultClient = &http.Client{Timeout: 30 * time.Second}

type Options struct {
	Headers    map[string]string
	Query      map[string]string
	Timeout    time.Duration
	Retries    int
	RetryDelay time.Duration
	Client     *http.Client
	Debug      bool
}

type Response struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

func (r *Response) String() string {
	return string(r.Body)
}

func (r *Response) JSON(v interface{}) error {
	return json.Unmarshal(r.Body, v)
}

func debugf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[goreq] "+format+"\n", args...)
}

// Get performs an HTTP GET request. opt may be nil for defaults.
func Get(url string, opt *Options) (*Response, error) {
	return do(http.MethodGet, url, nil, opt)
}

// Post performs an HTTP POST request. opt may be nil for defaults.
func Post(url string, body interface{}, opt *Options) (*Response, error) {
	return do(http.MethodPost, url, body, opt)
}

func GetJSON(url string, opt *Options) (json.RawMessage, error) {
	resp, err := Get(url, opt)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(resp.Body), nil
}

func PostJSON(url string, body interface{}, opt *Options) (json.RawMessage, error) {
	resp, err := Post(url, body, opt)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(resp.Body), nil
}

func GetType[T any](url string, opt *Options) (T, error) {
	resp, err := Get(url, opt)
	return unmarshalResp[T](resp, err, opt != nil && opt.Debug)
}

func PostType[T any](url string, body interface{}, opt *Options) (T, error) {
	resp, err := Post(url, body, opt)
	return unmarshalResp[T](resp, err, opt != nil && opt.Debug)
}

func Delete(url string, opt *Options) (*Response, error) {
	return do(http.MethodDelete, url, nil, opt)
}

func DeleteJSON(url string, opt *Options) (json.RawMessage, error) {
	resp, err := Delete(url, opt)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(resp.Body), nil
}

func DeleteType[T any](url string, opt *Options) (T, error) {
	resp, err := Delete(url, opt)
	return unmarshalResp[T](resp, err, opt != nil && opt.Debug)
}

// unmarshalResp checks the status code and unmarshals, including the
// response body in any error so failures are self-explanatory.
func unmarshalResp[T any](resp *Response, err error, debug bool) (T, error) {
	var result T
	if err != nil {
		return result, err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if debug {
			debugf("non-2xx status %d, headers: %v", resp.StatusCode, resp.Headers)
		}
		return result, fmt.Errorf("status %d: %s", resp.StatusCode, resp.Body)
	}

	if jsonErr := json.Unmarshal(resp.Body, &result); jsonErr != nil {
		if debug {
			debugf("unmarshal failed into %T: %v", result, jsonErr)
			debugf("raw body: %s", resp.Body)
			debugf("content-type: %s", resp.Headers.Get("Content-Type"))
		}
		return result, fmt.Errorf("failed to unmarshal response (status %d, content-type %q) into %T: %w: body: %s",
			resp.StatusCode, resp.Headers.Get("Content-Type"), result, jsonErr, resp.Body)
	}
	return result, nil
}

func do(method, rawURL string, body interface{}, opt *Options) (*Response, error) {
	debug := opt != nil && opt.Debug

	retries := 0
	retryDelay := 500 * time.Millisecond
	if opt != nil {
		retries = opt.Retries
		if opt.RetryDelay > 0 {
			retryDelay = opt.RetryDelay
		}
	}

	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(float64(retryDelay) * math.Pow(2, float64(attempt-1)))
			jitter := time.Duration(rand.Int63n(int64(backoff / 2)))
			if debug {
				debugf("retry %d/%d after %v (last error: %v)", attempt, retries, backoff+jitter, lastErr)
			}
			time.Sleep(backoff + jitter)
		}

		resp, err := doOnce(method, rawURL, body, opt)
		if err != nil {
			lastErr = err
			continue
		}

		if resp.StatusCode >= 500 && attempt < retries {
			lastErr = fmt.Errorf("%s: server error %d: %s", method, resp.StatusCode, resp.Body)
			continue
		}

		return resp, nil
	}

	return nil, fmt.Errorf("%s %s: failed after %d attempts: %w", method, rawURL, retries+1, lastErr)
}

func doOnce(method, rawURL string, body interface{}, opt *Options) (*Response, error) {
	debug := opt != nil && opt.Debug

	var bodyReader io.Reader
	var bodyDesc string // for debug only

	if body != nil {
		switch v := body.(type) {
		case []byte:
			bodyReader = bytes.NewReader(v)
			bodyDesc = string(v)
		case string:
			bodyReader = strings.NewReader(v)
			bodyDesc = v
		case io.Reader:
			bodyReader = v
			bodyDesc = "(io.Reader — not shown)"
		default:
			jsonBytes, err := json.Marshal(v)
			if err != nil {
				if debug {
					debugf("body marshal failed for %T: %v", v, err)
				}
				return nil, fmt.Errorf("%s %s: failed to marshal body: %w", method, rawURL, err)
			}
			bodyReader = bytes.NewReader(jsonBytes)
			bodyDesc = string(jsonBytes)
		}
	}

	req, err := http.NewRequest(method, rawURL, bodyReader)
	if err != nil {
		if debug {
			debugf("request creation failed: %v", err)
		}
		return nil, fmt.Errorf("%s %s: failed to create request: %w", method, rawURL, err)
	}

	if opt != nil {
		for k, v := range opt.Headers {
			req.Header.Set(k, v)
		}
		if len(opt.Query) > 0 {
			q := req.URL.Query()
			for k, v := range opt.Query {
				q.Set(k, v)
			}
			req.URL.RawQuery = q.Encode()
		}
	}

	if method == http.MethodPost && req.Header.Get("Content-Type") == "" {
		switch body.(type) {
		case []byte, string, io.Reader:
			// leave it to the caller
		default:
			if body != nil {
				req.Header.Set("Content-Type", "application/json")
			}
		}
	}

	client := DefaultClient
	if opt != nil && opt.Client != nil {
		client = opt.Client
	} else if opt != nil && opt.Timeout > 0 {
		client = &http.Client{Timeout: opt.Timeout}
	}

	if debug {
		debugf("→ %s %s", method, req.URL.String())
		debugf("  headers: %v", req.Header)
		if bodyDesc != "" {
			debugf("  body: %s", bodyDesc)
		}
	}

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		if debug {
			debugf("← transport error after %v: %v", time.Since(start), err)
		}
		return nil, fmt.Errorf("%s %s: %w", method, rawURL, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		if debug {
			debugf("← body read failed: %v", err)
		}
		return nil, fmt.Errorf("%s %s: failed to read response: %w", method, rawURL, err)
	}

	if debug {
		debugf("← %d in %v, content-type: %s", resp.StatusCode, time.Since(start), resp.Header.Get("Content-Type"))
		debugf("  body: %s", respBody)
	}

	return &Response{
		StatusCode: resp.StatusCode,
		Headers:    resp.Header,
		Body:       respBody,
	}, nil
}
