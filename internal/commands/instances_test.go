package commands

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runcrate/cli/internal/api"
)

func TestParseGPUFlag(t *testing.T) {
	tests := []struct {
		name            string
		gpuFlag         string
		gpuCountFlag    int
		gpuCountChanged bool
		wantType        string
		wantCount       int
		wantErr         bool
	}{
		{
			name:      "colon syntax H100:2",
			gpuFlag:   "H100:2",
			wantType:  "H100",
			wantCount: 2,
		},
		{
			name:      "colon syntax A100:4",
			gpuFlag:   "A100:4",
			wantType:  "A100",
			wantCount: 4,
		},
		{
			name:      "colon syntax single GPU",
			gpuFlag:   "L4:1",
			wantType:  "L4",
			wantCount: 1,
		},
		{
			name:         "plain type with default count",
			gpuFlag:      "H100",
			gpuCountFlag: 1,
			wantType:     "H100",
			wantCount:    1,
		},
		{
			name:            "plain type with explicit gpu-count",
			gpuFlag:         "H100",
			gpuCountFlag:    4,
			gpuCountChanged: true,
			wantType:        "H100",
			wantCount:       4,
		},
		{
			name:            "colon syntax conflicts with gpu-count",
			gpuFlag:         "H100:2",
			gpuCountFlag:    4,
			gpuCountChanged: true,
			wantErr:         true,
		},
		{
			name:    "colon with invalid count",
			gpuFlag: "H100:abc",
			wantErr: true,
		},
		{
			name:    "colon with zero count",
			gpuFlag: "H100:0",
			wantErr: true,
		},
		{
			name:    "colon with negative count",
			gpuFlag: "H100:-1",
			wantErr: true,
		},
		{
			name:         "empty gpu flag",
			gpuFlag:      "",
			wantType:     "",
			wantCount:    1,
			gpuCountFlag: 1,
		},
		{
			name:         "empty gpu flag with types default",
			gpuFlag:      "",
			gpuCountFlag: 0,
			wantType:     "",
			wantCount:    0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotType, gotCount, err := parseGPUFlag(tt.gpuFlag, tt.gpuCountFlag, tt.gpuCountChanged)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotType != tt.wantType {
				t.Errorf("type = %q, want %q", gotType, tt.wantType)
			}
			if gotCount != tt.wantCount {
				t.Errorf("count = %d, want %d", gotCount, tt.wantCount)
			}
		})
	}
}

func TestParseMinutesFlag(t *testing.T) {
	tests := []struct {
		name       string
		value      string
		maxMinutes int
		want       int
		wantNil    bool
		wantErr    bool
	}{
		{name: "unset", value: "", maxMinutes: maxRuntimeMaxMinutes, wantNil: true},
		{name: "below minimum", value: "4m", maxMinutes: maxRuntimeMaxMinutes, wantErr: true},
		{name: "minimum", value: "5m", maxMinutes: maxRuntimeMaxMinutes, want: 5},
		{name: "hours and minutes", value: "1h30m", maxMinutes: maxRuntimeMaxMinutes, want: 90},
		{name: "minutes over an hour", value: "90m", maxMinutes: maxRuntimeMaxMinutes, want: 90},
		{name: "max runtime ceiling", value: "168h", maxMinutes: maxRuntimeMaxMinutes, want: 10080},
		{name: "above max runtime ceiling", value: "169h", maxMinutes: maxRuntimeMaxMinutes, wantErr: true},
		{name: "seconds", value: "30s", maxMinutes: maxRuntimeMaxMinutes, wantErr: true},
		{name: "not whole minutes", value: "5m30s", maxMinutes: maxRuntimeMaxMinutes, wantErr: true},
		{name: "days are not a Go duration", value: "2d", maxMinutes: maxRuntimeMaxMinutes, wantErr: true},
		{name: "bare number", value: "30", maxMinutes: maxRuntimeMaxMinutes, wantErr: true},
		{name: "negative", value: "-30m", maxMinutes: maxRuntimeMaxMinutes, wantErr: true},
		{name: "idle ceiling", value: "24h", maxMinutes: idleStopMaxMinutes, want: 1440},
		{name: "above idle ceiling", value: "25h", maxMinutes: idleStopMaxMinutes, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseMinutesFlag("max-runtime", tt.value, tt.maxMinutes)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got none", tt.value)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantNil {
				if got != nil {
					t.Fatalf("got %d, want nil", *got)
				}
				return
			}
			if got == nil || *got != tt.want {
				t.Fatalf("got %v, want %d", got, tt.want)
			}
		})
	}
}

func TestFormatMinutes(t *testing.T) {
	for minutes, want := range map[int]string{5: "5m", 60: "1h", 90: "1h30m", 1440: "24h", 10080: "168h"} {
		if got := formatMinutes(minutes); got != want {
			t.Errorf("formatMinutes(%d) = %q, want %q", minutes, got, want)
		}
	}
}

func TestParseAutoStopFlag(t *testing.T) {
	if v, err := parseAutoStopFlag("max-runtime", "off", maxRuntimeMaxMinutes); err != nil || v != nil {
		t.Errorf("off = %v, %v; want nil, nil", v, err)
	}
	if v, err := parseAutoStopFlag("max-runtime", "OFF", maxRuntimeMaxMinutes); err != nil || v != nil {
		t.Errorf("OFF = %v, %v; want nil, nil", v, err)
	}
	if v, err := parseAutoStopFlag("max-runtime", "8h", maxRuntimeMaxMinutes); err != nil || v == nil || *v != 480 {
		t.Errorf("8h = %v, %v; want 480", v, err)
	}
	if _, err := parseAutoStopFlag("idle-stop", "25h", idleStopMaxMinutes); err == nil {
		t.Error("25h idle stop accepted, want out of range")
	}
	// An explicit empty value must not read as off.
	if _, err := parseAutoStopFlag("max-runtime", "", maxRuntimeMaxMinutes); err == nil {
		t.Error("empty value accepted, want an error")
	}
}

// resetCreateFlags puts the flags of `instances create` back to their defaults after a test sets some.
func resetCreateFlags(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		for _, name := range []string{"name", "gpu", "gpu-count", "type-id", "auto-stop-action"} {
			f := instancesCreateCmd.Flags().Lookup(name)
			f.Value.Set(f.DefValue)
			f.Changed = false
		}
	})
}

// --gpu-count defaults to 1, and the server refuses a gpu_count beside a type id that is not the type's
// (a CPU type has 0 GPUs, a big type 8): with --type-id a count is sent only when the user gave one.
func TestBuildInstanceRequestGPUCountBesideTypeID(t *testing.T) {
	tests := []struct {
		name  string
		flags map[string]string
		want  int
	}{
		{"a type id alone sends no count", map[string]string{"type-id": "cpu-box"}, 0},
		{"a type id with --gpu-count sends it", map[string]string{"type-id": "h100x8", "gpu-count": "8"}, 8},
		{"a type id with the colon form sends its count", map[string]string{"type-id": "h100x2", "gpu": "H100:2"}, 2},
		{"auto-deploy without a count is one GPU", map[string]string{"gpu": "H100"}, 1},
		{"auto-deploy with the colon form", map[string]string{"gpu": "A100:4"}, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetCreateFlags(t)
			instancesCreateCmd.Flags().Set("name", "box")
			for name, value := range tt.flags {
				if err := instancesCreateCmd.Flags().Set(name, value); err != nil {
					t.Fatalf("set --%s: %v", name, err)
				}
			}
			req, err := buildInstanceRequest(instancesCreateCmd)
			if err != nil {
				t.Fatalf("buildInstanceRequest: %v", err)
			}
			if req.GPUCount != tt.want {
				t.Errorf("GPUCount = %d, want %d", req.GPUCount, tt.want)
			}
			if body, _ := json.Marshal(req); tt.want == 0 && strings.Contains(string(body), "gpu_count") {
				t.Errorf("body %s carries gpu_count", body)
			}
		})
	}
}

func TestParseAutoStopActionFlag(t *testing.T) {
	for _, valid := range []struct{ in, want string }{{"", ""}, {"pause", "pause"}, {"PAUSE", "pause"}, {"terminate", "terminate"}} {
		got, err := parseAutoStopActionFlag(valid.in)
		if err != nil || got != valid.want {
			t.Errorf("parseAutoStopActionFlag(%q) = %q, %v; want %q, nil", valid.in, got, err, valid.want)
		}
	}
	if _, err := parseAutoStopActionFlag("hibernate"); err == nil {
		t.Error("expected error for invalid --auto-stop-action")
	}
}

func TestBuildInstanceRequest_AutoStopAction(t *testing.T) {
	resetCreateFlags(t)
	instancesCreateCmd.Flags().Set("name", "box")
	instancesCreateCmd.Flags().Set("gpu", "H100")
	instancesCreateCmd.Flags().Set("auto-stop-action", "pause")

	req, err := buildInstanceRequest(instancesCreateCmd)
	if err != nil {
		t.Fatalf("buildInstanceRequest: %v", err)
	}
	if req.AutoStopAction != "pause" {
		t.Errorf("AutoStopAction = %q, want pause", req.AutoStopAction)
	}
}

func TestPauseResumeHelpers(t *testing.T) {
	if got := statusColor("paused"); got != "◐ paused" {
		t.Errorf("statusColor(paused) = %q, want ◐ paused", got)
	}
	if got := statusColor("pausing"); got != "◌ pausing" {
		t.Errorf("statusColor(pausing) = %q, want ◌ pausing", got)
	}
	if got := stopReasonText("paused"); got != "Paused on request" {
		t.Errorf("stopReasonText(paused) = %q", got)
	}
	for in, want := range map[string]string{
		"user":        "Paused on request",
		"idle":        "Paused when idle",
		"max_runtime": "Paused at max runtime",
		"scheduled":   "Paused on schedule",
	} {
		if got := pauseReasonText(in); got != want {
			t.Errorf("pauseReasonText(%q) = %q, want %q", in, got, want)
		}
	}
	if got := formatWorkspaceBytes(2 * 1024 * 1024 * 1024); got != "2.00 GB" {
		t.Errorf("formatWorkspaceBytes = %q, want 2.00 GB", got)
	}
	if got := formatResumeVolumeLine(api.ResumeVolumeStatus{ID: "vol-1", SizeGB: 0, Status: "deleted"}); got != "vol-1 (deleted)" {
		t.Errorf("formatResumeVolumeLine(deleted) = %q", got)
	}
	alts := decodeResumeOptionsFromDetails([]map[string]any{
		{"option_id": "opt-a100", "gpu_type": "A100_80G", "gpu_count": 1, "location": "Oslo, Norway", "hourly_rate": 1.43},
	})
	if len(alts) != 1 || alts[0].OptionID != "opt-a100" || alts[0].GPUType != "A100_80G" {
		t.Errorf("decodeResumeOptionsFromDetails = %+v", alts)
	}

	// Verify both top-level and subcommand pause/resume commands exist cleanly
	for _, name := range []string{"pause", "resume"} {
		if _, _, err := rootCmd.Find([]string{name}); err != nil {
			t.Errorf("root command missing %q: %v", name, err)
		}
		if _, _, err := instancesCmd.Find([]string{name}); err != nil {
			t.Errorf("instances command missing %q: %v", name, err)
		}
	}
}

func TestValidateResumeOptions(t *testing.T) {
	// Whitespace --option is rejected instead of bypassing preview
	ws := resumeOptions{optionID: "   ", optionChanged: true}
	if err := validateResumeOptions(&ws); err == nil {
		t.Error("expected error for whitespace --option")
	}
	// NaN and +Inf are rejected
	for _, bad := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		o := resumeOptions{expectedRate: bad, expectedChanged: true}
		if err := validateResumeOptions(&o); err == nil {
			t.Errorf("expected error for --expected-rate %v", bad)
		}
		m := resumeOptions{maxPrice: bad, maxPriceChanged: true}
		if err := validateResumeOptions(&m); err == nil {
			t.Errorf("expected error for --max-price %v", bad)
		}
	}
	ok := resumeOptions{optionID: "  opt-1  ", optionChanged: true, expectedRate: 2.041, expectedChanged: true}
	if err := validateResumeOptions(&ok); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok.optionID != "opt-1" {
		t.Errorf("optionID not trimmed: %q", ok.optionID)
	}
}

func TestRunPauseAndResumeFlows(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1":
			w.Write([]byte(`{"data":{"id":"inst-1","name":"train","status":"paused"}}`))
		case r.Method == "POST" && r.URL.Path == "/api/v1/instances/inst-1/pause":
			w.Write([]byte(`{"data":{"id":"inst-1","status":"paused","paused_at":"2026-12-22T12:00:00Z","paused_reason":"user","cost_per_hour":0,"workspace_used_bytes":1073741824,"storage":{"id":"vol-1","name":"data","size_gb":100,"backend":"runcrate"}}}`))
		case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1/resume":
			w.Write([]byte(`{"data":{"instance_id":"inst-1","name":"train","paused_at":"2026-12-22T12:00:00Z","paused_reason":"user","last_hourly_rate":0.2041,"out_of_stock":false,"incomplete":true,"exact_matches":[{"option_id":"opt-1","gpu_type":"RTX 3090","gpu_count":1,"region":"perth-australia-1","location":"Perth, Australia","hourly_rate":0.2041,"deployment_type":"vm","host_tier":"community","capacity_tier":"spot","minimum_billed_minutes":60}],"alternatives":[],"volume":{"id":"vol-1","size_gb":100,"status":"active","attachable":true},"quoted_at":"2026-12-22T12:05:00Z"}}`))
		case r.Method == "POST" && r.URL.Path == "/api/v1/instances/inst-1/resume":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["option_id"] == "oos" {
				w.WriteHeader(http.StatusConflict)
				w.Write([]byte(`{"error":{"code":"OUT_OF_STOCK","message":"1x H100 is out of stock","details":{"alternatives":[{"option_id":"opt-a100","gpu_type":"A100_80G","gpu_count":1,"location":"Oslo, Norway","hourly_rate":1.43,"deployment_type":"vm","host_tier":"datacenter"}]}}}`))
				return
			}
			w.Write([]byte(`{"data":{"id":"inst-2","resumed_from":"inst-1","name":"train","status":"deploying","gpu_type":"RTX 3090","gpu_count":1,"region":"perth-australia-1","location":"Perth, Australia","cost_per_hour":0.2041,"storage_id":"vol-1"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := api.NewClient("rc_live_test", server.URL)

	// Volume-only pause prints prominent warning at the bottom
	var buf bytes.Buffer
	if err := runPauseWithClient(&buf, client, "inst-1", false); err != nil {
		t.Fatalf("runPauseWithClient: %v", err)
	}
	pauseOut := buf.String()
	for _, want := range []string{
		"$0.00/hr",
		"runcrate resume inst-1",
		"WARNING: Only /workspace was saved on this instance.",
		"outside /workspace will not persist when you resume.",
	} {
		if !strings.Contains(pauseOut, want) {
			t.Errorf("volume-only pause output missing %q:\n%s", want, pauseOut)
		}
	}
	if strings.LastIndex(pauseOut, "WARNING:") < strings.LastIndex(pauseOut, "runcrate resume inst-1") {
		t.Errorf("expected volume-only warning at bottom of pause output:\n%s", pauseOut)
	}

	// Resume preview prints exact float rate, tier flags, community/spot/min tags, and incomplete note
	buf.Reset()
	if err := runResumeWithClient(strings.NewReader(""), &buf, &bytes.Buffer{}, client, "inst-1", resumeOptions{includeCommunity: true, includeSpot: true}); err != nil {
		t.Fatalf("runResumeWithClient(preview): %v", err)
	}
	out := buf.String()
	for _, want := range []string{"--expected-rate 0.2041", "--include-community --include-spot", "community, spot, min 1h", "Some regions did not respond"} {
		if !strings.Contains(out, want) {
			t.Errorf("preview output missing %q:\n%s", want, out)
		}
	}

	// Resume OUT_OF_STOCK prints cross-GPU alternatives table and returns error
	buf.Reset()
	err := runResumeWithClient(nil, &buf, nil, client, "inst-1", resumeOptions{optionID: "oos", optionChanged: true})
	if err == nil {
		t.Fatal("expected OUT_OF_STOCK error")
	}
	if !strings.Contains(buf.String(), "opt-a100") || !strings.Contains(buf.String(), "--option <option-id>") {
		t.Errorf("OUT_OF_STOCK output missing alternatives table:\n%s", buf.String())
	}

	// Resume confirmed prints new instance receipt
	buf.Reset()
	if err := runResumeWithClient(nil, &buf, nil, client, "inst-1", resumeOptions{confirm: true}); err != nil {
		t.Fatalf("runResumeWithClient(confirm): %v", err)
	}
	if !strings.Contains(buf.String(), "inst-2") || !strings.Contains(buf.String(), "Resumed from: inst-1") {
		t.Errorf("unexpected confirm output:\n%s", buf.String())
	}
}

func TestRunPause_FullEnvSuppressesVolumeOnlyWarning(t *testing.T) {
	cases := []struct {
		name         string
		statusCode   int
		body         string
		wantContains []string
	}{
		{
			name:       "202 full-env pausing",
			statusCode: http.StatusAccepted,
			body:       `{"data":{"id":"inst-1","status":"pausing","pause_phase":"capturing","snapshot_id":"snap-1","paused_reason":"user","workspace_used_bytes":52428800,"storage":{"id":"vol-1","name":"data","size_gb":100,"backend":"runcrate"}}}`,
			wantContains: []string{
				"Instance pausing: inst-1",
				"◌ pausing",
				"Phase:       capturing",
				"Full environment + /workspace",
				"runcrate instances status inst-1",
				"runcrate resume inst-1",
			},
		},
		{
			name:       "200 idempotent full-env paused",
			statusCode: http.StatusOK,
			body:       `{"data":{"id":"inst-1","status":"paused","paused_at":"2026-12-27T05:00:00Z","paused_reason":"user","cost_per_hour":0,"workspace_used_bytes":52428800,"storage":{"id":"vol-1","name":"data","size_gb":100,"backend":"runcrate"},"env_snapshot":{"id":"snap-1","uncompressed_bytes":1073741824,"compressed_bytes":268435456}}}`,
			wantContains: []string{
				"Instance paused: inst-1",
				"◐ paused",
				"$0.00/hr",
				"Full environment + /workspace",
				"runcrate resume inst-1",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1":
					w.Write([]byte(`{"data":{"id":"inst-1","name":"train","status":"running"}}`))
				case r.Method == "POST" && r.URL.Path == "/api/v1/instances/inst-1/pause":
					w.WriteHeader(tc.statusCode)
					w.Write([]byte(tc.body))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()

			var buf bytes.Buffer
			if err := runPauseWithClient(&buf, api.NewClient("rc_live_test", server.URL), "inst-1", false); err != nil {
				t.Fatalf("runPauseWithClient: %v", err)
			}
			out := buf.String()
			for _, want := range tc.wantContains {
				if !strings.Contains(out, want) {
					t.Errorf("output missing %q:\n%s", want, out)
				}
			}
			if strings.Contains(out, "WARNING:") || strings.Contains(out, "Only /workspace was saved") {
				t.Errorf("full-env pause unexpectedly printed volume-only warning:\n%s", out)
			}
		})
	}
}

func TestRunResume_InteractiveAndPipedConfirmation(t *testing.T) {
	defaultQuote := `{"data":{"instance_id":"inst-1","name":"mono-mi350x","paused_at":"2026-12-27T04:00:00Z","paused_reason":"user","last_hourly_rate":2.49,"out_of_stock":false,"incomplete":false,"exact_matches":[{"option_id":"opt-1","gpu_type":"MI350X","gpu_count":1,"region":"dallas-usa-1","location":"Dallas, USA","hourly_rate":2.49,"deployment_type":"vm","host_tier":"datacenter"},{"option_id":"opt-2","gpu_type":"MI350X","gpu_count":1,"region":"virginia-usa-1","location":"Virginia, USA","hourly_rate":1.95,"deployment_type":"vm","host_tier":"community","capacity_tier":"spot"}],"alternatives":[],"volume":{"id":"vol-1","size_gb":100,"status":"active","attachable":true},"quoted_at":"2026-12-27T04:05:00Z"}}`

	t.Run("piped echo y launches with quoted rate", func(t *testing.T) {
		var postCount int
		var gotReq api.ResumeRequest
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1":
				w.Write([]byte(`{"data":{"id":"inst-1","name":"mono-mi350x","status":"paused"}}`))
			case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1/resume":
				w.Write([]byte(defaultQuote))
			case r.Method == "POST" && r.URL.Path == "/api/v1/instances/inst-1/resume":
				postCount++
				json.NewDecoder(r.Body).Decode(&gotReq)
				w.Write([]byte(`{"data":{"id":"inst-2","resumed_from":"inst-1","name":"mono-mi350x","status":"deploying","gpu_type":"MI350X","gpu_count":1,"region":"dallas-usa-1","location":"Dallas, USA","cost_per_hour":2.49,"storage_id":"vol-1"}}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer server.Close()

		var out, errOut bytes.Buffer
		if err := runResumeWithClient(strings.NewReader("y\n"), &out, &errOut, api.NewClient("rc_live_test", server.URL), "inst-1", resumeOptions{}); err != nil {
			t.Fatalf("runResumeWithClient: %v", err)
		}
		if postCount != 1 {
			t.Fatalf("POST /resume count = %d, want 1", postCount)
		}
		if !gotReq.Confirm || gotReq.OptionID != "" {
			t.Errorf("unexpected POST body: %+v", gotReq)
		}
		if gotReq.ExpectedHourlyRate == nil || *gotReq.ExpectedHourlyRate != 2.49 {
			t.Errorf("expected_hourly_rate = %v, want 2.49", gotReq.ExpectedHourlyRate)
		}
		if !strings.Contains(errOut.String(), "Resume on 1x MI350X ($2.49/hr in Dallas, USA)? [y/N]") {
			t.Errorf("prompt missing on stderr: %q", errOut.String())
		}
		if !strings.Contains(out.String(), "Instance resuming: mono-mi350x (MI350X)") || !strings.Contains(out.String(), "New ID:       inst-2") {
			t.Errorf("resume receipt missing on stdout:\n%s", out.String())
		}
	})

	t.Run("piped printf y without newline launches", func(t *testing.T) {
		var postCount int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1":
				w.Write([]byte(`{"data":{"id":"inst-1","name":"mono-mi350x","status":"paused"}}`))
			case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1/resume":
				w.Write([]byte(defaultQuote))
			case r.Method == "POST" && r.URL.Path == "/api/v1/instances/inst-1/resume":
				postCount++
				w.Write([]byte(`{"data":{"id":"inst-2","resumed_from":"inst-1","name":"mono-mi350x","status":"deploying","gpu_type":"MI350X","gpu_count":1,"location":"Dallas, USA","cost_per_hour":2.49}}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer server.Close()

		var out, errOut bytes.Buffer
		if err := runResumeWithClient(strings.NewReader("y"), &out, &errOut, api.NewClient("rc_live_test", server.URL), "inst-1", resumeOptions{}); err != nil {
			t.Fatalf("runResumeWithClient: %v", err)
		}
		if postCount != 1 {
			t.Fatalf("POST /resume count = %d, want 1", postCount)
		}
	})

	t.Run("piped yes respects max-price and carries tier flags", func(t *testing.T) {
		var gotReq api.ResumeRequest
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1":
				w.Write([]byte(`{"data":{"id":"inst-1","name":"mono-mi350x","status":"paused"}}`))
			case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1/resume":
				w.Write([]byte(defaultQuote))
			case r.Method == "POST" && r.URL.Path == "/api/v1/instances/inst-1/resume":
				json.NewDecoder(r.Body).Decode(&gotReq)
				w.Write([]byte(`{"data":{"id":"inst-2","resumed_from":"inst-1","name":"mono-mi350x","status":"deploying","gpu_type":"MI350X","gpu_count":1,"location":"Virginia, USA","cost_per_hour":1.95}}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer server.Close()

		var out, errOut bytes.Buffer
		opts := resumeOptions{maxPrice: 2.00, maxPriceChanged: true}
		if err := runResumeWithClient(strings.NewReader("YES\n"), &out, &errOut, api.NewClient("rc_live_test", server.URL), "inst-1", opts); err != nil {
			t.Fatalf("runResumeWithClient: %v", err)
		}
		if !strings.Contains(errOut.String(), "$1.95/hr in Virginia, USA") {
			t.Errorf("prompt did not select option within --max-price: %q", errOut.String())
		}
		if !strings.Contains(out.String(), "--yes --expected-rate 1.95 --max-price 2 --include-community --include-spot") {
			t.Errorf("preview hint missing --max-price flag:\n%s", out.String())
		}
		if gotReq.ExpectedHourlyRate == nil || *gotReq.ExpectedHourlyRate != 1.95 {
			t.Errorf("expected_hourly_rate = %v, want 1.95", gotReq.ExpectedHourlyRate)
		}
		if gotReq.MaxHourlyRate == nil || *gotReq.MaxHourlyRate != 2.00 {
			t.Errorf("max_hourly_rate = %v, want 2.00", gotReq.MaxHourlyRate)
		}
		if !gotReq.IncludeCommunity || !gotReq.IncludeSpot {
			t.Errorf("tier flags not carried for matched option: %+v", gotReq)
		}
	})

	t.Run("piped y preserves explicit --expected-rate", func(t *testing.T) {
		var gotReq api.ResumeRequest
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1":
				w.Write([]byte(`{"data":{"id":"inst-1","name":"mono-mi350x","status":"paused"}}`))
			case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1/resume":
				w.Write([]byte(defaultQuote))
			case r.Method == "POST" && r.URL.Path == "/api/v1/instances/inst-1/resume":
				json.NewDecoder(r.Body).Decode(&gotReq)
				w.Write([]byte(`{"data":{"id":"inst-2","resumed_from":"inst-1","name":"mono-mi350x","status":"deploying","gpu_type":"MI350X","gpu_count":1,"location":"Dallas, USA","cost_per_hour":2.49}}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer server.Close()

		opts := resumeOptions{expectedRate: 2.50, expectedChanged: true}
		if err := runResumeWithClient(strings.NewReader("y\n"), &bytes.Buffer{}, &bytes.Buffer{}, api.NewClient("rc_live_test", server.URL), "inst-1", opts); err != nil {
			t.Fatalf("runResumeWithClient: %v", err)
		}
		if gotReq.ExpectedHourlyRate == nil || *gotReq.ExpectedHourlyRate != 2.50 {
			t.Errorf("expected_hourly_rate = %v, want 2.50", gotReq.ExpectedHourlyRate)
		}
	})

	t.Run("piped n and bare Enter decline without POST", func(t *testing.T) {
		for _, input := range []string{"n\n", "\n"} {
			var postCount int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1":
					w.Write([]byte(`{"data":{"id":"inst-1","name":"mono-mi350x","status":"paused"}}`))
				case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1/resume":
					w.Write([]byte(defaultQuote))
				case r.Method == "POST" && r.URL.Path == "/api/v1/instances/inst-1/resume":
					postCount++
					w.WriteHeader(http.StatusInternalServerError)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))

			var out bytes.Buffer
			err := runResumeWithClient(strings.NewReader(input), &out, &bytes.Buffer{}, api.NewClient("rc_live_test", server.URL), "inst-1", resumeOptions{})
			server.Close()
			if err != nil {
				t.Fatalf("runResumeWithClient(%q): %v", input, err)
			}
			if postCount != 0 {
				t.Errorf("POST /resume count for %q = %d, want 0", input, postCount)
			}
			if !strings.Contains(out.String(), "Instance remains paused at $0.00/hr.") {
				t.Errorf("missing declined message for %q:\n%s", input, out.String())
			}
		}
	})

	t.Run("empty EOF stdin stays preview-only without POST", func(t *testing.T) {
		var postCount int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1":
				w.Write([]byte(`{"data":{"id":"inst-1","name":"mono-mi350x","status":"paused"}}`))
			case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1/resume":
				w.Write([]byte(defaultQuote))
			case r.Method == "POST":
				postCount++
				w.WriteHeader(http.StatusInternalServerError)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer server.Close()

		var out bytes.Buffer
		if err := runResumeWithClient(strings.NewReader(""), &out, &bytes.Buffer{}, api.NewClient("rc_live_test", server.URL), "inst-1", resumeOptions{}); err != nil {
			t.Fatalf("runResumeWithClient: %v", err)
		}
		if postCount != 0 {
			t.Errorf("POST /resume count = %d, want 0", postCount)
		}
		if !strings.Contains(out.String(), "--yes --expected-rate 2.49") {
			t.Errorf("expected preview hint on stdout:\n%s", out.String())
		}
	})

	t.Run("never prompts on out-of-stock, blocked volume, over max-price, or --json", func(t *testing.T) {
		noPromptCases := []struct {
			name  string
			quote string
			opts  resumeOptions
		}{
			{
				name:  "out of stock",
				quote: `{"data":{"instance_id":"inst-1","name":"mono-mi350x","out_of_stock":true,"exact_matches":[],"alternatives":[{"option_id":"opt-alt","gpu_type":"H100","gpu_count":1,"location":"Oslo, Norway","hourly_rate":2.49,"deployment_type":"vm","host_tier":"datacenter"}],"volume":{"id":"vol-1","size_gb":100,"status":"active","attachable":true}}}`,
			},
			{
				name:  "blocked volume",
				quote: `{"data":{"instance_id":"inst-1","name":"mono-mi350x","out_of_stock":false,"exact_matches":[{"option_id":"opt-1","gpu_type":"MI350X","gpu_count":1,"location":"Dallas, USA","hourly_rate":2.49,"deployment_type":"vm","host_tier":"datacenter"}],"alternatives":[],"volume":{"id":"vol-1","size_gb":100,"status":"active","attachable":false,"error":"Volume is currently mounted on another instance."}}}`,
			},
			{
				name:  "blocked volume with empty id (VOLUME_DELETED)",
				quote: `{"data":{"instance_id":"inst-1","name":"mono-mi350x","out_of_stock":false,"exact_matches":[{"option_id":"opt-1","gpu_type":"MI350X","gpu_count":1,"location":"Dallas, USA","hourly_rate":2.49,"deployment_type":"vm","host_tier":"datacenter"}],"alternatives":[],"volume":{"id":"","attachable":false,"code":"VOLUME_DELETED","error":"No storage volume is recorded on this paused instance."}}}`,
			},
			{
				name:  "all exact matches exceed max-price",
				quote: defaultQuote,
				opts:  resumeOptions{maxPrice: 1.00, maxPriceChanged: true},
			},
			{
				name:  "json preview",
				quote: defaultQuote,
				opts:  resumeOptions{asJSON: true},
			},
		}

		for _, tc := range noPromptCases {
			t.Run(tc.name, func(t *testing.T) {
				var postCount int
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch {
					case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1":
						w.Write([]byte(`{"data":{"id":"inst-1","name":"mono-mi350x","status":"paused"}}`))
					case r.Method == "GET" && r.URL.Path == "/api/v1/instances/inst-1/resume":
						w.Write([]byte(tc.quote))
					case r.Method == "POST":
						postCount++
						w.WriteHeader(http.StatusInternalServerError)
					default:
						w.WriteHeader(http.StatusNotFound)
					}
				}))
				defer server.Close()

				var out, errOut bytes.Buffer
				if err := runResumeWithClient(strings.NewReader("y\n"), &out, &errOut, api.NewClient("rc_live_test", server.URL), "inst-1", tc.opts); err != nil {
					t.Fatalf("runResumeWithClient: %v", err)
				}
				if postCount != 0 {
					t.Errorf("POST /resume count = %d, want 0", postCount)
				}
				if errOut.Len() != 0 {
					t.Errorf("unexpected prompt written to stderr: %q", errOut.String())
				}
				if strings.HasPrefix(tc.name, "blocked volume") && strings.Contains(out.String(), "--yes --expected-rate") {
					t.Errorf("blocked volume unexpectedly printed actionable --yes hint:\n%s", out.String())
				}
				if tc.opts.asJSON {
					var parsed api.ResumeQuote
					if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
						t.Errorf("invalid JSON output: %v\n%s", err, out.String())
					}
				}
			})
		}
	})
}

func TestFormatScheduleRunResult_PausingVsPaused(t *testing.T) {
	pausing := formatScheduleRunResult(&api.ScheduleRun{
		Paused: &api.PauseResponse{ID: "inst-1", Status: "pausing"},
	})
	if strings.Contains(pausing, "$0/hr") || !strings.Contains(pausing, "Pausing instance inst-1") {
		t.Errorf("unexpected pausing schedule message: %q", pausing)
	}
	paused := formatScheduleRunResult(&api.ScheduleRun{
		Paused: &api.PauseResponse{ID: "inst-1", Status: "paused"},
	})
	if !strings.Contains(paused, "Paused instance inst-1") || !strings.Contains(paused, "$0/hr") {
		t.Errorf("unexpected paused schedule message: %q", paused)
	}
}
