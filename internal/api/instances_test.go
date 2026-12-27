package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func mockInstancesServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		// List instances
		case r.Method == "GET" && r.URL.Path == "/api/v1/instances":
			json.NewEncoder(w).Encode(map[string]any{
				"data": []Instance{
					{ID: "inst-1", Name: "my-gpu", Status: "running", GPUType: "A100", GPUCount: 1, IP: "10.0.0.1", CostPerHour: 1.42},
					{ID: "inst-2", Name: "train-box", Status: "deploying", GPUType: "H100", GPUCount: 8, CostPerHour: 12.0},
				},
			})

		// List types
		case r.Method == "GET" && r.URL.Path == "/api/v1/instances/types":
			gpu := r.URL.Query().Get("gpu_type")
			types := []InstanceType{
				{ID: "type-a100", GPUType: "A100", GPUCount: 1, CPUCores: 30, MemoryGB: 200, StorageGB: 512, Region: "mumbai-india-1", HourlyRate: 1.42},
				{ID: "type-h100", GPUType: "H100", GPUCount: 1, CPUCores: 32, MemoryGB: 256, StorageGB: 1024, Region: "us-east-1", HourlyRate: 3.50},
			}
			if gpu != "" {
				filtered := []InstanceType{}
				for _, t := range types {
					if t.GPUType == gpu {
						filtered = append(filtered, t)
					}
				}
				types = filtered
			}
			json.NewEncoder(w).Encode(map[string]any{"data": types})

		// Get instance
		case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1":
			json.NewEncoder(w).Encode(map[string]any{
				"data": Instance{ID: "inst-1", Name: "my-gpu", Status: "running", GPUType: "A100", GPUCount: 1, IP: "10.0.0.1", CostPerHour: 1.42, Region: "mumbai"},
			})

		// Get instance status
		case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1/status":
			json.NewEncoder(w).Encode(map[string]any{
				"data": InstanceStatus{ID: "inst-1", Status: "running", IP: "10.0.0.1"},
			})

		// Create instance
		case r.Method == "POST" && r.URL.Path == "/api/v1/instances":
			var req CreateInstanceRequest
			json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{
				"data": Instance{ID: "inst-new", Name: req.Name, Status: "creating", GPUType: req.GPUType, GPUCount: 1, CostPerHour: 1.42},
			})

		// Delete instance
		case r.Method == "DELETE" && r.URL.Path == "/api/v1/instances/inst-1":
			w.WriteHeader(http.StatusNoContent)

		// SSH certificate
		case r.Method == "POST" && r.URL.Path == "/api/v1/instances/inst-1/ssh-certificate":
			json.NewEncoder(w).Encode(map[string]any{
				"data": SSHCertificateResponse{Certificate: "ssh-ed25519-cert-v01@openssh.com AAAA...", IP: "10.0.0.1", User: "root", Port: 22},
			})

		// Not found
		case r.Method == "GET" && r.URL.Path == "/api/v1/instances/not-found":
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "NOT_FOUND", "message": "Instance not found"}})

		// Delete not found
		case r.Method == "DELETE" && r.URL.Path == "/api/v1/instances/not-found":
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "NOT_FOUND", "message": "Instance not found"}})

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestListInstances(t *testing.T) {
	server := mockInstancesServer(t)
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	instances, err := client.ListInstances("")
	if err != nil {
		t.Fatalf("ListInstances() error: %v", err)
	}
	if len(instances) != 2 {
		t.Fatalf("got %d instances, want 2", len(instances))
	}
	if instances[0].Name != "my-gpu" {
		t.Errorf("first instance name = %q, want %q", instances[0].Name, "my-gpu")
	}
	if instances[1].Status != "deploying" {
		t.Errorf("second instance status = %q, want %q", instances[1].Status, "deploying")
	}
}

func TestListInstanceTypes(t *testing.T) {
	server := mockInstancesServer(t)
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	// Unfiltered
	types, err := client.ListInstanceTypes("", "", 0)
	if err != nil {
		t.Fatalf("ListInstanceTypes() error: %v", err)
	}
	if len(types) != 2 {
		t.Fatalf("got %d types, want 2", len(types))
	}

	// Filtered by GPU
	types, err = client.ListInstanceTypes("A100", "", 0)
	if err != nil {
		t.Fatalf("ListInstanceTypes(A100) error: %v", err)
	}
	if len(types) != 1 {
		t.Fatalf("got %d types for A100, want 1", len(types))
	}
	if types[0].GPUType != "A100" {
		t.Errorf("filtered type = %q, want A100", types[0].GPUType)
	}
}

func TestGetInstance(t *testing.T) {
	server := mockInstancesServer(t)
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	inst, err := client.GetInstance("inst-1")
	if err != nil {
		t.Fatalf("GetInstance() error: %v", err)
	}
	if inst.Name != "my-gpu" {
		t.Errorf("name = %q, want %q", inst.Name, "my-gpu")
	}
	if inst.IP != "10.0.0.1" {
		t.Errorf("IP = %q, want %q", inst.IP, "10.0.0.1")
	}
}

func TestGetInstance_NotFound(t *testing.T) {
	server := mockInstancesServer(t)
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	_, err := client.GetInstance("not-found")
	if err == nil {
		t.Fatal("expected error for not-found instance, got nil")
	}
}

func TestGetInstanceStatus(t *testing.T) {
	server := mockInstancesServer(t)
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	status, err := client.GetInstanceStatus("inst-1")
	if err != nil {
		t.Fatalf("GetInstanceStatus() error: %v", err)
	}
	if status.Status != "running" {
		t.Errorf("status = %q, want %q", status.Status, "running")
	}
	if status.IP != "10.0.0.1" {
		t.Errorf("IP = %q, want %q", status.IP, "10.0.0.1")
	}
}

func TestCreateInstance(t *testing.T) {
	server := mockInstancesServer(t)
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	inst, err := client.CreateInstance(CreateInstanceRequest{
		Name:    "new-instance",
		GPUType: "A100",
	})
	if err != nil {
		t.Fatalf("CreateInstance() error: %v", err)
	}
	if inst.ID != "inst-new" {
		t.Errorf("ID = %q, want %q", inst.ID, "inst-new")
	}
	if inst.Name != "new-instance" {
		t.Errorf("name = %q, want %q", inst.Name, "new-instance")
	}
	if inst.Status != "creating" {
		t.Errorf("status = %q, want %q", inst.Status, "creating")
	}
}

// The API attaches a volume only when the body names it as storage_id, and leaves it out otherwise.
func TestCreateInstanceSendsVolumeAsStorageID(t *testing.T) {
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"data": Instance{ID: "inst-new"}})
	}))
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	for _, req := range []CreateInstanceRequest{
		{Name: "with-volume", GPUType: "H100", StorageID: "vol-1"},
		{Name: "without", GPUType: "H100"},
	} {
		if _, err := client.CreateInstance(req); err != nil {
			t.Fatalf("CreateInstance(%s) error: %v", req.Name, err)
		}
	}
	if got := bodies[0]["storage_id"]; got != "vol-1" {
		t.Errorf("storage_id = %v, want vol-1", got)
	}
	if _, ok := bodies[1]["storage_id"]; ok {
		t.Errorf("storage_id sent without a volume: %v", bodies[1])
	}
}

func TestDeleteInstance(t *testing.T) {
	server := mockInstancesServer(t)
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	err := client.DeleteInstance("inst-1")
	if err != nil {
		t.Errorf("DeleteInstance() error: %v", err)
	}
}

func TestDeleteInstance_NotFound(t *testing.T) {
	server := mockInstancesServer(t)
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	err := client.DeleteInstance("not-found")
	if err == nil {
		t.Fatal("expected error for not-found delete, got nil")
	}
}

func TestGetSSHCertificate(t *testing.T) {
	server := mockInstancesServer(t)
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	cert, err := client.GetSSHCertificate("inst-1", "ssh-ed25519 AAAA...")
	if err != nil {
		t.Fatalf("GetSSHCertificate() error: %v", err)
	}
	if cert.IP != "10.0.0.1" {
		t.Errorf("IP = %q, want %q", cert.IP, "10.0.0.1")
	}
	if cert.User != "root" {
		t.Errorf("user = %q, want %q", cert.User, "root")
	}
	if cert.Port != 22 {
		t.Errorf("port = %d, want 22", cert.Port)
	}
	if cert.Certificate == "" {
		t.Error("certificate is empty")
	}
}

func TestCreateInstance_AutoStopFields(t *testing.T) {
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"data":{"id":"inst-new","max_runtime_minutes":240,"idle_shutdown_minutes":null,` +
			`"auto_stop_at":"2026-10-20T16:00:00.000Z","stop_reason":null}}`))
	}))
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	maxRuntime := 240
	inst, err := client.CreateInstance(CreateInstanceRequest{Name: "a", GPUType: "H100", MaxRuntimeMinutes: &maxRuntime})
	if err != nil {
		t.Fatalf("CreateInstance() error: %v", err)
	}
	if _, err := client.CreateInstance(CreateInstanceRequest{Name: "b", GPUType: "H100"}); err != nil {
		t.Fatalf("CreateInstance() error: %v", err)
	}

	if got := bodies[0]["max_runtime_minutes"]; got != float64(240) {
		t.Errorf("max_runtime_minutes sent = %v, want 240", got)
	}
	if _, ok := bodies[0]["idle_shutdown_minutes"]; ok {
		t.Error("idle_shutdown_minutes sent although unset")
	}
	for _, key := range []string{"max_runtime_minutes", "idle_shutdown_minutes"} {
		if _, ok := bodies[1][key]; ok {
			t.Errorf("%s sent although unset", key)
		}
	}

	if inst.MaxRuntimeMinutes == nil || *inst.MaxRuntimeMinutes != 240 {
		t.Errorf("MaxRuntimeMinutes = %v, want 240", inst.MaxRuntimeMinutes)
	}
	if inst.IdleShutdownMinutes != nil {
		t.Errorf("IdleShutdownMinutes = %v, want nil", *inst.IdleShutdownMinutes)
	}
	if inst.AutoStopAt == nil || *inst.AutoStopAt != "2026-10-20T16:00:00.000Z" {
		t.Errorf("AutoStopAt = %v, want 2026-10-20T16:00:00.000Z", inst.AutoStopAt)
	}
	if inst.StopReason != nil {
		t.Errorf("StopReason = %q, want nil", *inst.StopReason)
	}
}

func TestIsBudgetReached(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"budget reached", http.StatusPaymentRequired,
			`{"error":{"code":"BUDGET_REACHED","message":"Environment budget reached"}}`, true},
		{"budget reached lowercase code", http.StatusPaymentRequired,
			`{"error":{"code":"budget_reached","message":"Environment budget reached"}}`, true},
		{"low balance is a different 402", http.StatusPaymentRequired,
			`{"error":{"code":"insufficient_credits","message":"Add credits"}}`, false},
		{"other error", http.StatusBadRequest,
			`{"error":{"code":"bad_request","message":"max_runtime_minutes must be between 5 and 10080"}}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			}))
			defer server.Close()

			_, err := NewClient("rc_live_test", server.URL).CreateInstance(CreateInstanceRequest{Name: "a"})
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if got := IsBudgetReached(err); got != tt.want {
				t.Errorf("IsBudgetReached(%v) = %v, want %v", err, got, tt.want)
			}
		})
	}
}

func TestUpdateInstanceAutoStop_SendsOnlyGivenFields(t *testing.T) {
	var method, path string
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body = nil
		json.NewDecoder(r.Body).Decode(&body)
		w.Write([]byte(`{"data":{"id":"inst-1","max_runtime_minutes":480,"idle_shutdown_minutes":null,` +
			`"auto_stop_at":"2026-10-20T18:00:00.000Z"}}`))
	}))
	defer server.Close()
	client := NewClient("rc_live_test", server.URL)

	maxRuntime := 480
	inst, err := client.UpdateInstanceAutoStop("inst-1", map[string]any{
		"max_runtime_minutes":   &maxRuntime,
		"idle_shutdown_minutes": nil,
		"auto_stop_action":      "pause",
	})
	if err != nil {
		t.Fatalf("UpdateInstanceAutoStop() error: %v", err)
	}
	if method != "PATCH" || path != "/api/v1/instances/inst-1" {
		t.Errorf("request = %s %s, want PATCH /api/v1/instances/inst-1", method, path)
	}
	if got := body["max_runtime_minutes"]; got != float64(480) {
		t.Errorf("max_runtime_minutes sent = %v, want 480", got)
	}
	if got, ok := body["idle_shutdown_minutes"]; !ok || got != nil {
		t.Errorf("idle_shutdown_minutes sent = %v (present %v), want null", got, ok)
	}
	if got := body["auto_stop_action"]; got != "pause" {
		t.Errorf("auto_stop_action sent = %v, want pause", got)
	}
	if inst.AutoStopAt == nil || *inst.AutoStopAt != "2026-10-20T18:00:00.000Z" {
		t.Errorf("AutoStopAt = %v", inst.AutoStopAt)
	}

	if _, err := client.UpdateInstanceAutoStop("inst-1", map[string]any{"idle_shutdown_minutes": &maxRuntime}); err != nil {
		t.Fatalf("UpdateInstanceAutoStop() error: %v", err)
	}
	if _, ok := body["max_runtime_minutes"]; ok {
		t.Error("max_runtime_minutes sent although not given")
	}
}

func TestPauseInstance(t *testing.T) {
	var method, path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		w.Write([]byte(`{"data":{"id":"inst-1","status":"paused","paused_at":"2026-12-22T12:00:00Z","paused_reason":"user","cost_per_hour":0,"workspace_used_bytes":1073741824,"storage":{"id":"vol-1","name":"data","size_gb":100,"backend":"runcrate"}}}`))
	}))
	defer server.Close()

	res, err := NewClient("rc_live_test", server.URL).PauseInstance("inst-1")
	if err != nil {
		t.Fatalf("PauseInstance() error: %v", err)
	}
	if method != "POST" || path != "/api/v1/instances/inst-1/pause" {
		t.Errorf("request = %s %s, want POST /api/v1/instances/inst-1/pause", method, path)
	}
	if res.Status != "paused" || res.CostPerHour == nil || *res.CostPerHour != 0 {
		t.Errorf("unexpected response: %+v", res)
	}
	if res.Storage == nil || res.Storage.ID != "vol-1" || res.Storage.SizeGB != 100 {
		t.Errorf("unexpected storage: %+v", res.Storage)
	}
	if res.EnvSnapshot != nil || res.SnapshotID != "" || res.PausePhase != "" {
		t.Errorf("volume-only pause unexpectedly populated full-env fields: %+v", res)
	}
}

func TestPauseInstance_FullEnvResponses(t *testing.T) {
	t.Run("202 pausing", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"data":{"id":"inst-1","status":"pausing","pause_phase":"capturing","snapshot_id":"snap-1","paused_reason":"user","workspace_used_bytes":52428800,"storage":{"id":"vol-1","name":"data","size_gb":100,"backend":"runcrate"}}}`))
		}))
		defer server.Close()

		res, err := NewClient("rc_live_test", server.URL).PauseInstance("inst-1")
		if err != nil {
			t.Fatalf("PauseInstance() error: %v", err)
		}
		if res.Status != "pausing" || res.PausePhase != "capturing" || res.SnapshotID != "snap-1" {
			t.Errorf("unexpected pausing response: %+v", res)
		}
		if res.CostPerHour != nil {
			t.Errorf("expected nil CostPerHour on 202 pausing, got %v", *res.CostPerHour)
		}
		rawJSON, err := json.Marshal(res)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		if string(rawJSON) == "" || json.Valid(rawJSON) == false {
			t.Fatalf("invalid JSON: %s", rawJSON)
		}
		var m map[string]any
		if err := json.Unmarshal(rawJSON, &m); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}
		if _, has := m["cost_per_hour"]; has {
			t.Errorf("202 pausing JSON should omit cost_per_hour, got: %s", rawJSON)
		}
	})

	t.Run("200 idempotent paused with env_snapshot", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"data":{"id":"inst-1","status":"paused","paused_at":"2026-12-27T05:00:00Z","paused_reason":"user","cost_per_hour":0,"workspace_used_bytes":52428800,"storage":{"id":"vol-1","name":"data","size_gb":100,"backend":"runcrate"},"env_snapshot":{"id":"snap-1","uncompressed_bytes":1073741824,"compressed_bytes":268435456}}}`))
		}))
		defer server.Close()

		res, err := NewClient("rc_live_test", server.URL).PauseInstance("inst-1")
		if err != nil {
			t.Fatalf("PauseInstance() error: %v", err)
		}
		if res.EnvSnapshot == nil || res.EnvSnapshot.ID != "snap-1" || res.EnvSnapshot.CompressedBytes != 268435456 {
			t.Errorf("unexpected env_snapshot: %+v", res.EnvSnapshot)
		}
	})
}

func TestPauseInstance_CapacityOverflow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"error":{"code":"VOLUME_CAPACITY_EXCEEDED","message":"/workspace exceeds 100 GB volume limit. Your GPU is still running."}}`))
	}))
	defer server.Close()

	_, err := NewClient("rc_live_test", server.URL).PauseInstance("inst-1")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.Status != http.StatusConflict || apiErr.Code != "VOLUME_CAPACITY_EXCEEDED" {
		t.Errorf("unexpected APIError: %+v", apiErr)
	}
}

func TestGetResumeOptions(t *testing.T) {
	var rawQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		w.Write([]byte(`{"data":{"instance_id":"inst-1","name":"train","paused_at":"2026-12-22T12:00:00Z","paused_reason":"user","last_hourly_rate":2.5,"out_of_stock":false,"incomplete":false,"exact_matches":[{"option_id":"opt-h100","gpu_type":"H100","gpu_count":1,"region":"oslo-norway-1","location":"Oslo, Norway","hourly_rate":2.49,"deployment_type":"vm","host_tier":"datacenter"}],"alternatives":[],"volume":{"id":"vol-1","name":"data","size_gb":100,"backend":"runcrate","status":"active","attachable":true},"quoted_at":"2026-12-22T12:05:00Z"}}`))
	}))
	defer server.Close()

	quote, err := NewClient("rc_live_test", server.URL).GetResumeOptions("inst-1", true, true)
	if err != nil {
		t.Fatalf("GetResumeOptions() error: %v", err)
	}
	if rawQuery != "include_community=true&include_spot=true" {
		t.Errorf("query = %q, want include_community=true&include_spot=true", rawQuery)
	}
	if len(quote.ExactMatches) != 1 || quote.ExactMatches[0].OptionID != "opt-h100" {
		t.Errorf("exact matches = %+v", quote.ExactMatches)
	}
	if !quote.Volume.Attachable {
		t.Error("expected attachable volume")
	}
}

func TestResumeInstance_PreviewDecodingAndInstancePauseFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte(`{"data":{"id":"inst-1","name":"train","status":"paused","auto_stop_action":"pause","paused_at":"2026-12-22T12:00:00Z","paused_reason":"idle","pause_last_error":{"code":"VOLUME_CAPACITY_EXCEEDED","message":"Workspace too large","at":"2026-12-22T11:55:00Z"},"resumed_to":"inst-2"}}`))
			return
		}
		w.Write([]byte(`{"data":{"preview":true,"instance_id":"inst-1","message":"Pass confirm: true to resume.","exact_matches":[{"option_id":"opt-h100","gpu_type":"H100","gpu_count":1,"location":"Oslo, Norway","hourly_rate":2.49,"deployment_type":"vm","host_tier":"datacenter"}]}}`))
	}))
	defer server.Close()

	client := NewClient("rc_live_test", server.URL)
	inst, err := client.GetInstance("inst-1")
	if err != nil {
		t.Fatalf("GetInstance() error: %v", err)
	}
	if inst.PauseLastError == nil || inst.PauseLastError.Code != "VOLUME_CAPACITY_EXCEEDED" {
		t.Errorf("PauseLastError = %+v", inst.PauseLastError)
	}
	if inst.ResumedTo == nil || *inst.ResumedTo != "inst-2" {
		t.Errorf("ResumedTo = %v", inst.ResumedTo)
	}

	preview, err := client.ResumeInstance("inst-1", ResumeRequest{}, "")
	if err != nil {
		t.Fatalf("ResumeInstance(preview) error: %v", err)
	}
	if !preview.Preview || len(preview.ExactMatches) != 1 {
		t.Errorf("unexpected preview response: %+v", preview)
	}
}

func TestResumeInstance_IdempotencyAndOutOfStock(t *testing.T) {
	var gotHeader string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("Idempotency-Key")
		json.NewDecoder(r.Body).Decode(&gotBody)
		if gotBody["option_id"] == "oos-test" {
			w.WriteHeader(http.StatusConflict)
			w.Write([]byte(`{"error":{"code":"OUT_OF_STOCK","message":"1x H100 is out of stock","details":{"alternatives":[{"option_id":"opt-a100","gpu_type":"A100_80G","gpu_count":1,"location":"Oslo, Norway","hourly_rate":1.43,"deployment_type":"vm"}]}}}`))
			return
		}
		w.Write([]byte(`{"data":{"id":"inst-2","resumed_from":"inst-1","name":"train","status":"deploying","gpu_type":"H100","gpu_count":1,"region":"oslo-norway-1","location":"Oslo, Norway","cost_per_hour":2.49,"storage_id":"vol-1"}}`))
	}))
	defer server.Close()

	client := NewClient("rc_live_test", server.URL)
	rate := 2.49
	res, err := client.ResumeInstance("inst-1", ResumeRequest{
		OptionID:           "opt-h100",
		ExpectedHourlyRate: &rate,
		Confirm:            true,
	}, "resume-key-1")
	if err != nil {
		t.Fatalf("ResumeInstance() error: %v", err)
	}
	if gotHeader != "resume-key-1" {
		t.Errorf("Idempotency-Key = %q, want resume-key-1", gotHeader)
	}
	if res.ID != "inst-2" || res.ResumedFrom != "inst-1" {
		t.Errorf("unexpected response: %+v", res)
	}

	// Out of stock carries cross-GPU alternatives in APIError.Details
	_, err = client.ResumeInstance("inst-1", ResumeRequest{OptionID: "oos-test", Confirm: true}, "")
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.Code != "OUT_OF_STOCK" {
		t.Fatalf("expected OUT_OF_STOCK APIError, got %v", err)
	}
	if apiErr.Details["alternatives"] == nil {
		t.Error("expected alternatives in OUT_OF_STOCK details")
	}
}
