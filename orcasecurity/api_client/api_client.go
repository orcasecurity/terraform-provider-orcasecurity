package api_client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// httpDebugEnvVar gates verbose HTTP logging. When unset, the client emits no
// request/response detail — critical because those bodies carry integration
// secrets (API tokens, keys). Set it to any non-empty value to troubleshoot.
const httpDebugEnvVar = "ORCASECURITY_HTTP_DEBUG"

// defaultHTTPTimeout is the per-request timeout for the shared API client.
const defaultHTTPTimeout = 10 * time.Second

// debugf logs to stderr (never stdout — stdout is the go-plugin protocol channel
// Terraform speaks over) and only when httpDebugEnvVar is set.
func (c *APIClient) debugf(format string, a ...any) {
	if os.Getenv(httpDebugEnvVar) == "" {
		return
	}
	log.Printf(format, a...)
}

type APIClient struct {
	APIEndpoint string
	APIToken    string
	HTTPClient  *http.Client
	// disableTimeoutRetry skips retrying net.Error timeouts. Crown-jewel writes
	// set this: the server may have already committed the upsert before the
	// client times out, and replaying POST/DELETE re-runs expensive rescoring.
	disableTimeoutRetry bool
	// alertCategories is a pointer so clones share one per-run cache.
	alertCategories *alertCategoryCache
}

type alertCategoryCache struct {
	mu   sync.Mutex
	data []string
}

func NewAPIClient(endpoint, token *string) (*APIClient, error) {
	apiclient := APIClient{
		APIEndpoint:     *endpoint,
		APIToken:        *token,
		HTTPClient:      &http.Client{Timeout: defaultHTTPTimeout},
		alertCategories: &alertCategoryCache{},
	}
	return &apiclient, nil
}

// withHTTPTimeout returns a shallow client copy whose HTTP client uses timeout.
// The original client is unchanged (safe for concurrent resource operations).
func (c *APIClient) withHTTPTimeout(timeout time.Duration) *APIClient {
	clone := *c
	hc := *c.HTTPClient
	hc.Timeout = timeout
	clone.HTTPClient = &hc
	return &clone
}

// withoutTimeoutRetry returns a shallow client copy that does not retry
// client/transport timeouts (other retriable errors are unchanged).
func (c *APIClient) withoutTimeoutRetry() *APIClient {
	clone := *c
	clone.disableTimeoutRetry = true
	return &clone
}

// Convenience wrapper over http.Response
type APIResponse struct {
	_body    []byte
	response *http.Response
	// ambiguousWrite is set by the retry layer for a non-idempotent request whose status (502/504)
	// leaves it unknown whether the server applied it.
	ambiguousWrite bool
}

// Return response status code
func (resp *APIResponse) StatusCode() int {
	return resp.response.StatusCode
}

// Test if request was successful (<400)
func (resp *APIResponse) IsOk() bool {
	return resp.StatusCode() < 400
}

// Read response body.
// Careful, it contains full body in the memory.
// If you wish a memory-effective version then use Execute function
// that returns pointer to raw http.Response.
func (resp *APIResponse) Body() []byte {
	return resp._body
}

// Returns either response body or response error.
// Note, the error contains the message provided by API on unsuccessful request.
func (resp *APIResponse) Read() ([]byte, error) {
	return resp.Body(), resp.Error()
}

// Load response JSON into user struct.
func (resp *APIResponse) ReadJSON(typ interface{}) error {
	return json.Unmarshal(resp.Body(), typ)
}

// Return API error message.
// Returns nil if request was successful.
func (resp *APIResponse) Error() error {
	type errorType struct {
		Message string `json:"message,omitempty"`
		Error   string `json:"error,omitempty"`
	}
	if !resp.IsOk() {
		errorMessage := errorType{}
		err := json.Unmarshal(resp.Body(), &errorMessage)
		if err != nil {
			return fmt.Errorf("status: %d, %s", resp.StatusCode(), resp.Body())
		}
		message := errorMessage.Error
		if errorMessage.Message != "" {
			message = errorMessage.Message
		}
		return errors.New(message)
	}
	return nil
}

// Perform API call.
func (c *APIClient) Execute(req http.Request) (*http.Response, error) {
	req.Header.Set("authorization", fmt.Sprintf("Token %s", c.APIToken))
	req.Header.Set("content-type", "application/json")
	req.Header.Set("user-agent", "orca-terraform-provider (+https://registry.terraform.io/providers/orcasecurity)")
	return c.HTTPClient.Do(&req)
}

func (c *APIClient) doRequest(req http.Request) (*APIResponse, error) {
	c.debugf("Making request to: %s %s", req.Method, req.URL)

	resp, err := c.roundTripWithRetry(req)
	if err != nil {
		return nil, fmt.Errorf("request execution failed: %w", err)
	}

	c.debugf("Response Status: %d", resp.StatusCode())
	c.debugf("Response Body: %s", string(resp.Body()))

	if !resp.IsOk() {
		apiErr := resp.Error()
		err := error(&APIError{
			StatusCode: resp.StatusCode(),
			message: fmt.Sprintf("API returned error - status: %d, body: %s, error: %v",
				resp.StatusCode(), string(resp.Body()), apiErr),
		})
		if resp.ambiguousWrite {
			err = fmt.Errorf("%w: %w", ErrAmbiguousWrite, err)
		}
		return resp, err
	}

	return resp, nil
}

// APIError is the error returned for a non-2xx response; its text is the full status, body and message.
type APIError struct {
	StatusCode int
	message    string
}

func (e *APIError) Error() string { return e.message }

// Execute GET HTTP request.
func (c *APIClient) Get(path string) (*APIResponse, error) {
	req, err := http.NewRequest("GET", fmt.Sprintf("%s%s", c.APIEndpoint, path), nil)
	if err != nil {
		return nil, err
	}
	return c.doRequest(*req)
}

// Execute HEAD HTTP request
func (c *APIClient) Head(path string) (*APIResponse, error) {
	req, err := http.NewRequest("HEAD", fmt.Sprintf("%s%s", c.APIEndpoint, path), nil)
	if err != nil {
		return nil, err
	}
	return c.doRequest(*req)
}

// Execute POST HTTP request.
func (c *APIClient) Post(path string, data interface{}) (*APIResponse, error) {
	return withoutResponseOnError(c.send(context.Background(), http.MethodPost, path, data))
}

// PostCreate is Post for a create whose caller recovers an ambiguous outcome: after a timeout,
// dropped connection or 502/504 it returns ErrAmbiguousWrite instead of replaying the request.
func (c *APIClient) PostCreate(path string, data interface{}) (*APIResponse, error) {
	return withoutResponseOnError(c.sendOnce(http.MethodPost, path, data))
}

// Execute PUT HTTP request.
func (c *APIClient) Put(path string, data interface{}) (*APIResponse, error) {
	return c.send(context.Background(), http.MethodPut, path, data)
}

// PutCreate is PostCreate for an API that creates with PUT on the collection.
func (c *APIClient) PutCreate(path string, data interface{}) (*APIResponse, error) {
	return withoutResponseOnError(c.sendOnce(http.MethodPut, path, data))
}

// Execute PATCH HTTP request.
func (c *APIClient) Patch(path string, data interface{}) (*APIResponse, error) {
	return c.send(context.Background(), http.MethodPatch, path, data)
}

// sendOnce never replays the request after an ambiguous outcome; it returns ErrAmbiguousWrite instead.
func (c *APIClient) sendOnce(method, path string, data interface{}) (*APIResponse, error) {
	return c.send(noReplayContext(), method, path, data)
}

// send keeps the response on an API error so the caller can branch on its status.
func (c *APIClient) send(ctx context.Context, method, path string, data interface{}) (*APIResponse, error) {
	payload, err := json.Marshal(&data)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %v", err)
	}

	fullURL := fmt.Sprintf("%s%s", c.APIEndpoint, path)
	c.debugf("Making %s request to: %s", method, fullURL)

	req, err := http.NewRequestWithContext(ctx, method, fullURL, strings.NewReader(string(payload)))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %v, URL: %s", err, fullURL)
	}

	c.debugf("Request payload: %s", string(payload))

	response, err := c.doRequest(*req)
	if err != nil {
		// Do not append the request payload — it carries integration secrets and
		// this error surfaces to the user via diagnostics. doRequest already wraps
		// the server's response body for context.
		return response, fmt.Errorf("request failed: %w, URL: %s", err, fullURL)
	}

	return response, nil
}

func withoutResponseOnError(resp *APIResponse, err error) (*APIResponse, error) {
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// Execute DELETE HTTP request.
func (c *APIClient) Delete(path string) (*APIResponse, error) {
	req, err := http.NewRequest("DELETE", fmt.Sprintf("%s%s", c.APIEndpoint, path), nil)
	if err != nil {
		return nil, err
	}

	return c.doRequest(*req)
}

// DeleteWithBody executes a DELETE HTTP request carrying a JSON body. Some Orca
// RBAC endpoints (e.g. /api/rbac/access/user) identify the record by an id in
// the request body rather than in the URL path.
func (c *APIClient) DeleteWithBody(path string, data interface{}) (*APIResponse, error) {
	payload, err := json.Marshal(&data)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(
		"DELETE",
		fmt.Sprintf("%s%s", c.APIEndpoint, path),
		strings.NewReader(string(payload)),
	)
	if err != nil {
		return nil, err
	}

	return c.doRequest(*req)
}
