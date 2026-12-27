package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// PauseLastError records why a previous pause attempt aborted safely.
type PauseLastError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	At      string         `json:"at"`
	Details map[string]any `json:"details,omitempty"`
}

// Instance represents an instance from the v1 API.
type Instance struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Status      string  `json:"status"`
	GPUType     string  `json:"gpu_type"`
	GPUCount    int     `json:"gpu_count"`
	CPUCores    int     `json:"cpu_cores"`
	Memory      int     `json:"memory"`
	Storage     int     `json:"storage"`
	Region      string  `json:"region"`
	IP          string  `json:"ip"`
	OSImage     string  `json:"os_image"`
	CostPerHour float64 `json:"cost_per_hour"`
	DeployedAt  string  `json:"deployed_at"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`

	// Auto stop guardrails. nil means off (no limit) or, for AutoStopAt and
	// StopReason, not applicable yet.
	MaxRuntimeMinutes   *int    `json:"max_runtime_minutes"`
	IdleShutdownMinutes *int    `json:"idle_shutdown_minutes"`
	AutoStopAction      string  `json:"auto_stop_action,omitempty"`
	AutoStopAt          *string `json:"auto_stop_at"`
	StopReason          *string `json:"stop_reason"`

	// Pause & Resume state.
	PausedAt       *string         `json:"paused_at,omitempty"`
	PausedReason   *string         `json:"paused_reason,omitempty"`
	PauseLastError *PauseLastError `json:"pause_last_error,omitempty"`
	StorageID      *string         `json:"storage_id,omitempty"`
	ResumedFrom    *string         `json:"resumed_from,omitempty"`
	ResumedTo      *string         `json:"resumed_to,omitempty"`
}

// InstanceType represents an available GPU instance type.
type InstanceType struct {
	ID             string  `json:"id"`
	GPUType        string  `json:"gpu_type"`
	GPUCount       int     `json:"gpu_count"`
	CPUCores       int     `json:"cpu_cores"`
	MemoryGB       int     `json:"memory_gb"`
	StorageGB      int     `json:"storage_gb"`
	Region         string  `json:"region"`
	DeploymentType string  `json:"deployment_type"`
	HourlyRate     float64 `json:"hourly_rate"`
}

// InstanceStatus represents the live status of an instance.
type InstanceStatus struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	IP     string `json:"ip"`
}

// CreateInstanceRequest is the payload for creating an instance.
type CreateInstanceRequest struct {
	Name           string   `json:"name"`
	GPUType        string   `json:"gpu_type,omitempty"`
	GPUCount       int      `json:"gpu_count,omitempty"`
	Region         string   `json:"region,omitempty"`
	SSHKeyID       string   `json:"ssh_key_id,omitempty"`
	Template       string   `json:"template,omitempty"`
	InstanceTypeID string   `json:"instance_type_id,omitempty"`
	StorageID      string   `json:"storage_id,omitempty"`
	EnvVars        []EnvVar `json:"env_vars,omitempty"`
	StartupCmds    []string `json:"startup_commands,omitempty"`

	// Optional auto stop guardrails, in whole minutes. Omitted when nil.
	MaxRuntimeMinutes   *int   `json:"max_runtime_minutes,omitempty"`
	IdleShutdownMinutes *int   `json:"idle_shutdown_minutes,omitempty"`
	AutoStopAction      string `json:"auto_stop_action,omitempty"`
	IncludeCommunity    bool   `json:"include_community,omitempty"`
	IncludeSpot         bool   `json:"include_spot,omitempty"`
}

// PauseStorage summarizes the volume retained when an instance is paused.
type PauseStorage struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	SizeGB  int    `json:"size_gb"`
	Backend string `json:"backend"`
}

// PauseEnvSnapshot summarizes the full-environment OS snapshot retained when a
// full-environment instance is paused.
type PauseEnvSnapshot struct {
	ID                string `json:"id"`
	UncompressedBytes int64  `json:"uncompressed_bytes,omitempty"`
	CompressedBytes   int64  `json:"compressed_bytes,omitempty"`
}

// PauseResponse is returned by POST /api/v1/instances/{id}/pause.
type PauseResponse struct {
	ID                 string            `json:"id"`
	Status             string            `json:"status"`
	PausePhase         string            `json:"pause_phase,omitempty"`
	SnapshotID         string            `json:"snapshot_id,omitempty"`
	PausedAt           string            `json:"paused_at,omitempty"`
	PausedReason       string            `json:"paused_reason,omitempty"`
	CostPerHour        *float64          `json:"cost_per_hour,omitempty"`
	WorkspaceUsedBytes *int64            `json:"workspace_used_bytes"`
	Storage            *PauseStorage     `json:"storage"`
	EnvSnapshot        *PauseEnvSnapshot `json:"env_snapshot,omitempty"`
}

// ResumeOption is a live GPU option returned for resuming a paused instance.
type ResumeOption struct {
	OptionID             string  `json:"option_id"`
	GPUType              string  `json:"gpu_type"`
	GPUCount             int     `json:"gpu_count"`
	Region               string  `json:"region"`
	Location             string  `json:"location"`
	CountryCode          string  `json:"country_code"`
	HourlyRate           float64 `json:"hourly_rate"`
	DeploymentType       string  `json:"deployment_type"`
	HostTier             string  `json:"host_tier"`
	CapacityTier         string  `json:"capacity_tier,omitempty"`
	CPUCores             int     `json:"cpu_cores"`
	MemoryGB             int     `json:"memory_gb"`
	StorageGB            int     `json:"storage_gb"`
	MinimumBilledMinutes *int    `json:"minimum_billed_minutes,omitempty"`
	PCIeLinkWidth        int     `json:"pcie_link_width,omitempty"`
	PCIeLinkGen          int     `json:"pcie_link_gen,omitempty"`
}

// ResumeVolumeStatus reports whether the paused instance's volume can be attached.
type ResumeVolumeStatus struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	SizeGB     int    `json:"size_gb"`
	Backend    string `json:"backend"`
	Status     string `json:"status"`
	Attachable bool   `json:"attachable"`
	Code       string `json:"code,omitempty"`
	Error      string `json:"error,omitempty"`
}

// ResumeQuote is returned by GET /api/v1/instances/{id}/resume.
type ResumeQuote struct {
	InstanceID     string             `json:"instance_id"`
	Name           string             `json:"name"`
	PausedAt       string             `json:"paused_at"`
	PausedReason   string             `json:"paused_reason"`
	LastHourlyRate float64            `json:"last_hourly_rate"`
	OutOfStock     bool               `json:"out_of_stock"`
	Incomplete     bool               `json:"incomplete"`
	ExactMatches   []ResumeOption     `json:"exact_matches"`
	Alternatives   []ResumeOption     `json:"alternatives"`
	Volume         ResumeVolumeStatus `json:"volume"`
	CurrentBalance *float64           `json:"current_balance"`
	QuotedAt       string             `json:"quoted_at"`
}

// ResumeRequest is the body for POST /api/v1/instances/{id}/resume.
type ResumeRequest struct {
	OptionID           string   `json:"option_id,omitempty"`
	ExpectedHourlyRate *float64 `json:"expected_hourly_rate,omitempty"`
	MaxHourlyRate      *float64 `json:"max_hourly_rate,omitempty"`
	Confirm            bool     `json:"confirm,omitempty"`
	IncludeCommunity   bool     `json:"include_community,omitempty"`
	IncludeSpot        bool     `json:"include_spot,omitempty"`
}

// ResumeResponse is returned by POST /api/v1/instances/{id}/resume (live resume or preview).
type ResumeResponse struct {
	// Preview response fields when confirm is omitted/false.
	Preview        bool           `json:"preview,omitempty"`
	InstanceID     string         `json:"instance_id,omitempty"`
	SelectedOption *ResumeOption  `json:"selected_option,omitempty"`
	ExactMatches   []ResumeOption `json:"exact_matches,omitempty"`
	Alternatives   []ResumeOption `json:"alternatives,omitempty"`
	CurrentBalance *float64       `json:"current_balance,omitempty"`
	QuotedAt       string         `json:"quoted_at,omitempty"`
	Message        string         `json:"message,omitempty"`

	// Launched response fields when confirmed.
	ID          string  `json:"id,omitempty"`
	ResumedFrom string  `json:"resumed_from,omitempty"`
	Name        string  `json:"name,omitempty"`
	Status      string  `json:"status,omitempty"`
	GPUType     string  `json:"gpu_type,omitempty"`
	GPUCount    int     `json:"gpu_count,omitempty"`
	Region      string  `json:"region,omitempty"`
	Location    string  `json:"location,omitempty"`
	CostPerHour float64 `json:"cost_per_hour,omitempty"`
	StorageID   string  `json:"storage_id,omitempty"`
}

// EnvVar is a key-value pair for instance environment variables.
type EnvVar struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// apiEnvelope wraps the standard { data: T } response.
type apiEnvelope[T any] struct {
	Data T `json:"data"`
}

// SSHCertificateResponse is the response from the SSH certificate endpoint.
type SSHCertificateResponse struct {
	Certificate string `json:"certificate"`
	IP          string `json:"ip"`
	User        string `json:"user"`
	Port        int    `json:"port"`
}

// GetSSHCertificate requests a signed SSH certificate for an instance.
func (c *Client) GetSSHCertificate(instanceID, publicKey string) (*SSHCertificateResponse, error) {
	payload := fmt.Sprintf(`{"public_key":%q}`, publicKey)
	resp, err := c.do("POST", "/api/v1/instances/"+instanceID+"/ssh-certificate", strings.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if err := checkHTTPStatus(resp); err != nil {
		return nil, err
	}

	var result apiEnvelope[SSHCertificateResponse]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	return &result.Data, nil
}

// checkHTTPStatus returns an *APIError for non-2xx responses.
func checkHTTPStatus(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}

	var envelope errorEnvelope
	_ = json.NewDecoder(resp.Body).Decode(&envelope)
	apiErr := envelope.Error
	apiErr.Status = resp.StatusCode
	return &apiErr
}

// ListInstances returns all instances for the authenticated user.
func (c *Client) ListInstances(search string) ([]Instance, error) {
	path := "/api/v1/instances"
	if search != "" {
		path += "?search=" + search
	}

	resp, err := c.do("GET", path, nil)
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if err := checkHTTPStatus(resp); err != nil {
		return nil, err
	}

	var result apiEnvelope[[]Instance]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	return result.Data, nil
}

// ListInstanceTypes returns available GPU instance types with optional filters.
func (c *Client) ListInstanceTypes(gpuType, region string, gpuCount int) ([]InstanceType, error) {
	var params []string
	if gpuType != "" {
		params = append(params, "gpu_type="+gpuType)
	}
	if region != "" {
		params = append(params, "region="+region)
	}
	if gpuCount > 0 {
		params = append(params, fmt.Sprintf("gpu_count=%d", gpuCount))
	}

	path := "/api/v1/instances/types"
	if len(params) > 0 {
		path += "?" + strings.Join(params, "&")
	}

	resp, err := c.do("GET", path, nil)
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if err := checkHTTPStatus(resp); err != nil {
		return nil, err
	}

	var result apiEnvelope[[]InstanceType]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	return result.Data, nil
}

// GetInstance returns details for a single instance.
func (c *Client) GetInstance(id string) (*Instance, error) {
	resp, err := c.do("GET", "/api/v1/instances/"+id, nil)
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if err := checkHTTPStatus(resp); err != nil {
		return nil, err
	}

	var result apiEnvelope[Instance]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	return &result.Data, nil
}

// GetInstanceStatus returns the live status of an instance.
func (c *Client) GetInstanceStatus(id string) (*InstanceStatus, error) {
	resp, err := c.do("GET", "/api/v1/instances/"+id+"/status", nil)
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if err := checkHTTPStatus(resp); err != nil {
		return nil, err
	}

	var result apiEnvelope[InstanceStatus]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	return &result.Data, nil
}

// CreateInstance creates and provisions a new instance.
func (c *Client) CreateInstance(req CreateInstanceRequest) (*Instance, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("encoding request: %w", err)
	}

	resp, err := c.do("POST", "/api/v1/instances", strings.NewReader(string(body)))
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if err := checkHTTPStatus(resp); err != nil {
		return nil, err
	}

	var result apiEnvelope[Instance]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	return &result.Data, nil
}

// UpdateInstanceAutoStop changes a live instance's auto stop. Only the keys present
// in fields are sent ("max_runtime_minutes", "idle_shutdown_minutes", "auto_stop_action");
// a nil value sends null, which turns that limit off.
func (c *Client) UpdateInstanceAutoStop(id string, fields map[string]any) (*Instance, error) {
	body, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("encoding request: %w", err)
	}

	resp, err := c.do("PATCH", "/api/v1/instances/"+id, strings.NewReader(string(body)))
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if err := checkHTTPStatus(resp); err != nil {
		return nil, err
	}

	var result apiEnvelope[Instance]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	return &result.Data, nil
}

// PauseInstance flushes /workspace to the attached volume and releases the GPU ($0/hr compute).
func (c *Client) PauseInstance(id string) (*PauseResponse, error) {
	resp, err := c.do("POST", "/api/v1/instances/"+id+"/pause", strings.NewReader("{}"))
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if err := checkHTTPStatus(resp); err != nil {
		return nil, err
	}

	var result apiEnvelope[PauseResponse]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	return &result.Data, nil
}

// GetResumeOptions returns live GPU options and volume status for resuming a paused instance.
func (c *Client) GetResumeOptions(id string, includeCommunity, includeSpot bool) (*ResumeQuote, error) {
	var params []string
	if includeCommunity {
		params = append(params, "include_community=true")
	}
	if includeSpot {
		params = append(params, "include_spot=true")
	}
	path := "/api/v1/instances/" + id + "/resume"
	if len(params) > 0 {
		path += "?" + strings.Join(params, "&")
	}

	resp, err := c.do("GET", path, nil)
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if err := checkHTTPStatus(resp); err != nil {
		return nil, err
	}

	var result apiEnvelope[ResumeQuote]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	return &result.Data, nil
}

// ResumeInstance resumes a paused instance on an explicitly confirmed live GPU option.
func (c *Client) ResumeInstance(id string, req ResumeRequest, idempotencyKey string) (*ResumeResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("encoding request: %w", err)
	}

	var headers map[string]string
	if strings.TrimSpace(idempotencyKey) != "" {
		headers = map[string]string{"Idempotency-Key": strings.TrimSpace(idempotencyKey)}
	}
	resp, err := c.doCtxHeaders(context.Background(), "POST", "/api/v1/instances/"+id+"/resume", strings.NewReader(string(body)), headers)
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if err := checkHTTPStatus(resp); err != nil {
		return nil, err
	}

	var result apiEnvelope[ResumeResponse]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}
	return &result.Data, nil
}

// DeleteInstance terminates an instance.
func (c *Client) DeleteInstance(id string) error {
	resp, err := c.do("DELETE", "/api/v1/instances/"+id, nil)
	if err != nil {
		return fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 204 {
		return nil
	}
	return checkHTTPStatus(resp)
}
