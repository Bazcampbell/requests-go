# goreq

Simple HTTP request library for Go with retries, automatic JSON encoding, and custom client support.

## Install

```bash
go get github.com/Bazcampbell/goreq
```

## Usage

### GET

```go
resp, err := goreq.Get("https://api.example.com/users")
fmt.Println(resp.StatusCode)
fmt.Println(resp.String())
```

### POST

Pass a struct or map and it gets JSON-encoded automatically:

```go
resp, err := goreq.Post("https://api.example.com/users", map[string]string{
    "name": "Baz",
})
```

Also accepts `string`, `[]byte`, or `io.Reader` as the body.

### Parse JSON Response

```go
var users []User
resp, err := goreq.Get("https://api.example.com/users")
resp.JSON(&users)
```

### Options

```go
resp, err := goreq.Get("https://api.example.com/data", &goreq.Options{
    Headers:    map[string]string{"Authorization": "Bearer token"},
    Query:      map[string]string{"page": "1", "limit": "50"},
    Timeout:    10 * time.Second,
    Retries:    3,
    RetryDelay: time.Second,
})
```

| Option | Type | Default | Description |
|---|---|---|---|
| `Headers` | `map[string]string` | `nil` | Request headers |
| `Query` | `map[string]string` | `nil` | URL query parameters |
| `Timeout` | `time.Duration` | `30s` | Request timeout |
| `Retries` | `int` | `0` | Number of retry attempts |
| `RetryDelay` | `time.Duration` | `500ms` | Base delay between retries (exponential backoff with jitter) |
| `Client` | `*http.Client` | `nil` | Custom HTTP client (overrides `Timeout`) |

### Custom Client (Proxy, TLS, etc.)

```go
proxyURL, _ := url.Parse("http://127.0.0.1:8080")
client := &http.Client{
    Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
    Timeout:   15 * time.Second,
}

resp, err := goreq.Get("https://api.example.com/data", &goreq.Options{
    Client:  client,
    Retries: 3,
})
```
