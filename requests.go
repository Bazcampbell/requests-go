package goreq

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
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

// Get performs an HTTP GET request.
//
//	resp, err := goreq.Get("https://api.example.com/users")
//	resp, err := goreq.Get("https://api.example.com/users", &goreq.Options{
//	    Headers: map[string]string{"Authorization": "Bearer token"},
//	    Retries: 3,
//	})
func Get(url string, opts ...*Options) (*Response, error) {
	return do(http.MethodGet, url, nil, opts...)
}

// Post performs an HTTP POST request. Body can be []byte, string, io.Reader,
// or any other type which gets JSON-encoded automatically.
//
//	resp, err := goreq.Post("https://api.example.com/users", map[string]string{"name": "Baz"})
//	resp, err := goreq.Post("https://api.example.com/users", `{"name":"Baz"}`)
func Post(url string, body interface{}, opts ...*Options) (*Response, error) {
	return do(http.MethodPost, url, body, opts...)
}

// GetJSON performs a GET and returns the raw JSON response body.
func GetJSON(url string, opts ...*Options) (json.RawMessage, error) {
	resp, err := Get(url, opts...)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(resp.Body), nil
}

// PostJSON performs a POST and returns the raw JSON response body.
func PostJSON(url string, body interface{}, opts ...*Options) (json.RawMessage, error) {
	resp, err := Post(url, body, opts...)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(resp.Body), nil
}

// GetType performs a GET and unmarshals the JSON response into T.
func GetType[T any](url string, opts ...*Options) (T, error) {
	var result T
	resp, err := Get(url, opts...)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(resp.Body, &result); err != nil {
		return result, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return result, nil
}

// PostType performs a POST and unmarshals the JSON response into T.
func PostType[T any](url string, body interface{}, opts ...*Options) (T, error) {
	var result T
	resp, err := Post(url, body, opts...)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(resp.Body, &result); err != nil {
		return result, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return result, nil
}

func do(method, rawURL string, body interface{}, opts ...*Options) (*Response, error) {
	var opt *Options
	if len(opts) > 0 && opts[0] != nil {
		opt = opts[0]
	}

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
			time.Sleep(backoff + jitter)
		}

		resp, err := doOnce(method, rawURL, body, opt)
		if err != nil {
			lastErr = err
			continue
		}

		if resp.StatusCode >= 500 && attempt < retries {
			lastErr = fmt.Errorf("%s %s: server error %d: %s", method, rawURL, resp.StatusCode, string(resp.Body))
			continue
		}

		return resp, nil
	}

	return nil, fmt.Errorf("%s %s: failed after %d attempts: %w", method, rawURL, retries+1, lastErr)
}

func doOnce(method, rawURL string, body interface{}, opt *Options) (*Response, error) {
	var bodyReader io.Reader

	if body != nil {
		switch v := body.(type) {
		case []byte:
			bodyReader = bytes.NewReader(v)
		case string:
			bodyReader = strings.NewReader(v)
		case io.Reader:
			bodyReader = v
		default:
			jsonBytes, err := json.Marshal(v)
			if err != nil {
				return nil, fmt.Errorf("%s %s: failed to marshal body: %w", method, rawURL, err)
			}
			bodyReader = bytes.NewReader(jsonBytes)
		}
	}

	req, err := http.NewRequest(method, rawURL, bodyReader)
	if err != nil {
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

	// Auto-set Content-Type for POST if not already set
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

	debug := opt != nil && opt.Debug

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, rawURL, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to read response: %w", method, rawURL, err)
	}

	if debug {
		fmt.Printf("[DEBUG] %s %s → %d\n[DEBUG] Body: %s\n", method, rawURL, resp.StatusCode, string(respBody))
	}

	return &Response{
		StatusCode: resp.StatusCode,
		Headers:    resp.Header,
		Body:       respBody,
	}, nil
}
