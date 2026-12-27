package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/runcrate/cli/internal/api"
	"github.com/spf13/cobra"
)

// Auto stop limits accepted by the API, in minutes.
const (
	minAutoStopMinutes   = 5
	maxRuntimeMaxMinutes = 7 * 24 * 60 // 168h
	idleStopMaxMinutes   = 24 * 60     // 24h
)

const budgetReachedMessage = "This environment has reached its monthly budget. " +
	"An owner or admin can raise it in the dashboard."

// parseMinutesFlag parses a duration flag such as "30m", "4h" or "1h30m" into
// whole minutes within [minAutoStopMinutes, maxMinutes]. An empty value means the
// flag is unset and returns nil.
func parseMinutesFlag(flag, value string, maxMinutes int) (*int, error) {
	if value == "" {
		return nil, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return nil, fmt.Errorf("--%s %q is not a duration. Use a value like 30m, 4h or 1h30m", flag, value)
	}
	if d%time.Minute != 0 {
		return nil, fmt.Errorf("--%s %q must be a whole number of minutes, like 30m or 1h30m", flag, value)
	}
	minutes := int(d / time.Minute)
	if minutes < minAutoStopMinutes || minutes > maxMinutes {
		return nil, fmt.Errorf("--%s must be between %s and %s, got %s",
			flag, formatMinutes(minAutoStopMinutes), formatMinutes(maxMinutes), value)
	}
	return &minutes, nil
}

// parseAutoStopFlag parses an auto-stop change: "off" turns the limit off (nil),
// anything else is a duration as for create.
func parseAutoStopFlag(flag, value string, maxMinutes int) (*int, error) {
	if strings.EqualFold(value, "off") {
		return nil, nil
	}
	if value == "" {
		return nil, fmt.Errorf("--%s needs a duration like 30m or 4h, or off", flag)
	}
	return parseMinutesFlag(flag, value, maxMinutes)
}

// formatMinutes renders minutes the way the flags accept them: 30m, 4h, 1h30m.
func formatMinutes(minutes int) string {
	h, m := minutes/60, minutes%60
	switch {
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	default:
		return fmt.Sprintf("%dh%dm", h, m)
	}
}

// formatOptionalMinutes renders a nullable minute limit, "off" when unset.
func formatOptionalMinutes(minutes *int) string {
	if minutes == nil {
		return "off"
	}
	return formatMinutes(*minutes)
}

// stopReasonText maps the API stop_reason to plain words.
func stopReasonText(reason string) string {
	switch reason {
	case "user":
		return "Stopped on request"
	case "paused":
		return "Paused on request"
	case "max_runtime":
		return "Reached its max runtime"
	case "idle":
		return "Stopped when idle"
	case "budget":
		return "Environment budget reached"
	case "low_balance":
		return "Balance ran out"
	case "failed":
		return "Failed"
	case "system":
		return "Stopped by Runcrate"
	default:
		return reason
	}
}

// pauseReasonText maps the API paused_reason to plain words.
func pauseReasonText(reason string) string {
	switch reason {
	case "user":
		return "Paused on request"
	case "idle":
		return "Paused when idle"
	case "max_runtime":
		return "Paused at max runtime"
	case "scheduled":
		return "Paused on schedule"
	default:
		return reason
	}
}

func parseAutoStopActionFlag(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	v := strings.ToLower(strings.TrimSpace(value))
	if v != "pause" && v != "terminate" {
		return "", fmt.Errorf("--auto-stop-action must be \"pause\" or \"terminate\", got %q", value)
	}
	return v, nil
}

func formatWorkspaceBytes(b int64) string {
	const gib = 1024.0 * 1024.0 * 1024.0
	const mib = 1024.0 * 1024.0
	if b >= 1024*1024*1024 {
		return fmt.Sprintf("%.2f GB", float64(b)/gib)
	}
	if b >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(b)/mib)
	}
	return fmt.Sprintf("%d B", b)
}

// parseGPUFlag parses the --gpu flag value which may contain a colon-separated
// count (e.g. "H100:2"). Returns the GPU type and count. If --gpu-count was
// explicitly set alongside colon syntax, returns an error.
func parseGPUFlag(gpuFlag string, gpuCountFlag int, gpuCountChanged bool) (string, int, error) {
	if gpuFlag == "" {
		return "", gpuCountFlag, nil
	}

	parts := strings.SplitN(gpuFlag, ":", 2)
	if len(parts) == 2 {
		// Colon syntax: "H100:2"
		if gpuCountChanged {
			return "", 0, fmt.Errorf("cannot use both --gpu %s (colon syntax) and --gpu-count; pick one", gpuFlag)
		}
		count, err := strconv.Atoi(parts[1])
		if err != nil || count < 1 {
			return "", 0, fmt.Errorf("invalid GPU count in %q — expected a positive integer after the colon", gpuFlag)
		}
		return parts[0], count, nil
	}

	// No colon — use gpuCountFlag as-is (defaults to 1 for create, 0 for types)
	return gpuFlag, gpuCountFlag, nil
}

var jsonOutput bool

var instancesCmd = &cobra.Command{
	Use:     "instances",
	Aliases: []string{"i"},
	Short:   "Manage GPU instances",
}

// ── list ────────────────────────────────────────────────────────────────────

var instancesListCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   "List all instances",
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := loadClient()
		if err != nil {
			return err
		}

		search, _ := cmd.Flags().GetString("search")
		instances, err := client.ListInstances(search)
		if err != nil {
			return fmt.Errorf("fetching instances: %w", err)
		}

		if jsonOutput {
			return printJSON(instances)
		}

		quiet, _ := cmd.Flags().GetBool("quiet")
		if quiet {
			for _, inst := range instances {
				fmt.Println(inst.ID)
			}
			return nil
		}

		if len(instances) == 0 {
			fmt.Println("No instances found. Create one with: runcrate instances create")
			return nil
		}

		w := newTable()
		fmt.Fprintf(w, "NAME\tSTATUS\tGPU\tIP\t$/HR\n")
		for _, inst := range instances {
			gpu := inst.GPUType
			if inst.GPUCount > 1 {
				gpu = fmt.Sprintf("%dx %s", inst.GPUCount, inst.GPUType)
			}
			ip := inst.IP
			if ip == "" {
				ip = "-"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t$%.2f\n",
				truncate(inst.Name, 24),
				statusColor(inst.Status),
				gpu, ip, inst.CostPerHour,
			)
		}
		return w.Flush()
	},
}

// ── types ───────────────────────────────────────────────────────────────────

var instancesTypesCmd = &cobra.Command{
	Use:   "types",
	Short: "List available GPU types and pricing",
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := loadClient()
		if err != nil {
			return err
		}

		gpuRaw, _ := cmd.Flags().GetString("gpu")
		region, _ := cmd.Flags().GetString("region")
		gpuCountRaw, _ := cmd.Flags().GetInt("gpu-count")

		gpuType, gpuCount, err := parseGPUFlag(gpuRaw, gpuCountRaw, cmd.Flags().Changed("gpu-count"))
		if err != nil {
			return err
		}

		types, err := client.ListInstanceTypes(gpuType, region, gpuCount)
		if err != nil {
			return fmt.Errorf("fetching instance types: %w", err)
		}

		if jsonOutput {
			return printJSON(types)
		}

		if len(types) == 0 {
			fmt.Println("No GPU types available matching your filters.")
			return nil
		}

		w := newTable()
		fmt.Fprintf(w, "ID\tGPU\tCOUNT\tCPU\tRAM\tSTORAGE\tREGION\t$/HR\n")
		for _, t := range types {
			fmt.Fprintf(w, "%s\t%s\t%d\t%d cores\t%d GB\t%d GB\t%s\t$%.2f\n",
				t.ID,
				t.GPUType, t.GPUCount,
				t.CPUCores, t.MemoryGB, t.StorageGB,
				t.Region, t.HourlyRate,
			)
		}
		return w.Flush()
	},
}

// ── create ──────────────────────────────────────────────────────────────────

// addInstanceOnlyFlags registers the create flags that only an instance takes,
// shared by instances create and schedule create.
func addInstanceOnlyFlags(cmd *cobra.Command) {
	cmd.Flags().String("type-id", "", "Instance type ID from 'runcrate instances types'")
	cmd.Flags().String("idle-stop", "",
		"Stop the instance after this long with GPU use under 5% and nobody connected (SSH, web terminal or editor), 5m to 24h (e.g. 30m), GPU instances only. Recommended for unattended work")
}

// buildInstanceRequest turns the create flags (name, gpu, gpu-count, region,
// template, type-id, volume, max-runtime, idle-stop) into the create body.
func buildInstanceRequest(cmd *cobra.Command) (api.CreateInstanceRequest, error) {
	var req api.CreateInstanceRequest
	name, _ := cmd.Flags().GetString("name")
	gpuRaw, _ := cmd.Flags().GetString("gpu")
	gpuCountRaw, _ := cmd.Flags().GetInt("gpu-count")
	region, _ := cmd.Flags().GetString("region")
	template, _ := cmd.Flags().GetString("template")
	typeID, _ := cmd.Flags().GetString("type-id")
	volumeID, _ := cmd.Flags().GetString("volume")
	maxRuntimeRaw, _ := cmd.Flags().GetString("max-runtime")
	idleStopRaw, _ := cmd.Flags().GetString("idle-stop")

	maxRuntime, err := parseMinutesFlag("max-runtime", maxRuntimeRaw, maxRuntimeMaxMinutes)
	if err != nil {
		return req, err
	}
	idleStop, err := parseMinutesFlag("idle-stop", idleStopRaw, idleStopMaxMinutes)
	if err != nil {
		return req, err
	}

	gpuType, gpuCount, err := parseGPUFlag(gpuRaw, gpuCountRaw, cmd.Flags().Changed("gpu-count"))
	if err != nil {
		return req, err
	}

	// A type fixes its own GPU count (a CPU type has none) and the server refuses a gpu_count beside
	// instance_type_id that is not the type's. --gpu-count defaults to 1, so with --type-id send a
	// count only when the user gave one (the flag or the colon form).
	if typeID != "" && !cmd.Flags().Changed("gpu-count") && !strings.Contains(gpuRaw, ":") {
		gpuCount = 0
	}

	if name == "" {
		return req, fmt.Errorf("--name is required")
	}
	if gpuType == "" && typeID == "" {
		return req, fmt.Errorf("provide --gpu for auto-deploy or --type-id from 'runcrate instances types'")
	}

	var autoStopAction string
	if cmd.Flags().Lookup("auto-stop-action") != nil {
		rawAction, _ := cmd.Flags().GetString("auto-stop-action")
		parsedAction, err := parseAutoStopActionFlag(rawAction)
		if err != nil {
			return req, err
		}
		autoStopAction = parsedAction
	}

	return api.CreateInstanceRequest{
		Name:                name,
		GPUType:             gpuType,
		GPUCount:            gpuCount,
		Region:              region,
		Template:            template,
		InstanceTypeID:      typeID,
		MaxRuntimeMinutes:   maxRuntime,
		IdleShutdownMinutes: idleStop,
		AutoStopAction:      autoStopAction,
		StorageID:           volumeID,
	}, nil
}

var instancesCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create and deploy a new instance",
	Long: `Create and deploy a new instance.

For unattended or agent-run work, set --max-runtime and --idle-stop so the instance
does not keep billing after the job ends. Attach a storage volume with --volume
and pass --auto-stop-action pause to pause automatically ($0/hr compute) instead
of terminating.`,
	Example: "  runcrate instances create --name train --gpu H100 --max-runtime 4h --idle-stop 30m",
	RunE: func(cmd *cobra.Command, args []string) error {
		req, err := buildInstanceRequest(cmd)
		if err != nil {
			return err
		}
		volumeID := req.StorageID

		client, err := loadClient()
		if err != nil {
			return err
		}

		// Check for duplicate active instance name
		existing, _ := client.ListInstances("")
		for _, inst := range existing {
			if strings.EqualFold(inst.Name, req.Name) && isActiveInstance(inst.Status) {
				return fmt.Errorf("instance %q already exists (ID: %s, status: %s). Use a different name or delete it first", req.Name, inst.ID, inst.Status)
			}
		}

		instance, err := client.CreateInstance(req)
		if api.IsBudgetReached(err) {
			return errors.New(budgetReachedMessage)
		}
		if err != nil {
			return fmt.Errorf("creating instance: %w", err)
		}

		if jsonOutput {
			return printJSON(instance)
		}

		gpu := instance.GPUType
		if instance.GPUCount > 1 {
			gpu = fmt.Sprintf("%dx %s", instance.GPUCount, instance.GPUType)
		}

		fmt.Println()
		fmt.Printf("  Instance queued: %s (%s)\n", instance.Name, gpu)
		fmt.Printf("  ID:          %s\n", instance.ID)
		fmt.Printf("  Cost:        $%.2f/hr\n", instance.CostPerHour)
		fmt.Printf("  Max runtime: %s\n", formatOptionalMinutes(instance.MaxRuntimeMinutes))
		fmt.Printf("  Idle stop:   %s\n", formatOptionalMinutes(instance.IdleShutdownMinutes))
		if instance.AutoStopAction != "" {
			fmt.Printf("  On auto-stop: %s\n", instance.AutoStopAction)
		}
		if volumeID != "" {
			fmt.Printf("  Volume:      %s, at /workspace\n", volumeID)
		}
		fmt.Println()
		fmt.Println("  Provisioning in the background. Track with:")
		fmt.Printf("    runcrate instances status %s\n", instance.Name)
		fmt.Printf("    runcrate instances status %s\n", instance.ID)
		fmt.Println()
		fmt.Println("  Once running, connect with:")
		fmt.Printf("    runcrate ssh %s\n", instance.Name)
		fmt.Println()
		return nil
	},
}

// ── info ────────────────────────────────────────────────────────────────────

var instancesInfoCmd = &cobra.Command{
	Use:   "info <name-or-id>",
	Short: "Show instance details",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := loadClient()
		if err != nil {
			return err
		}

		id, err := resolveInstanceID(client, args[0])
		if err != nil {
			return err
		}

		instance, err := client.GetInstance(id)
		if err != nil {
			return fmt.Errorf("fetching instance: %w", err)
		}

		if jsonOutput {
			return printJSON(instance)
		}

		fmt.Println()
		fmt.Printf("  Name:         %s\n", instance.Name)
		fmt.Printf("  ID:           %s\n", instance.ID)
		fmt.Printf("  Status:       %s\n", statusColor(instance.Status))
		fmt.Printf("  GPU:          %dx %s\n", instance.GPUCount, instance.GPUType)
		fmt.Printf("  CPU:          %d cores\n", instance.CPUCores)
		fmt.Printf("  Memory:       %d GB\n", instance.Memory)
		fmt.Printf("  Storage:      %d GB\n", instance.Storage)
		fmt.Printf("  Region:       %s\n", instance.Region)
		if instance.IP != "" {
			fmt.Printf("  IP:           %s\n", instance.IP)
		}
		fmt.Printf("  Image:        %s\n", instance.OSImage)
		fmt.Printf("  Cost:         $%.2f/hr\n", instance.CostPerHour)
		fmt.Printf("  Max runtime:  %s\n", formatOptionalMinutes(instance.MaxRuntimeMinutes))
		fmt.Printf("  Idle stop:    %s\n", formatOptionalMinutes(instance.IdleShutdownMinutes))
		if instance.AutoStopAction != "" {
			fmt.Printf("  On auto-stop: %s\n", instance.AutoStopAction)
		}
		if instance.AutoStopAt != nil {
			fmt.Printf("  Auto stop at: %s\n", *instance.AutoStopAt)
		}
		if instance.PausedAt != nil {
			fmt.Printf("  Paused at:    %s\n", *instance.PausedAt)
		}
		if instance.PausedReason != nil {
			fmt.Printf("  Pause reason: %s\n", pauseReasonText(*instance.PausedReason))
		}
		if instance.PauseLastError != nil && instance.PauseLastError.Message != "" {
			fmt.Printf("  Pause error:  %s\n", instance.PauseLastError.Message)
		}
		if instance.StorageID != nil && *instance.StorageID != "" {
			fmt.Printf("  Volume:       %s\n", *instance.StorageID)
		}
		if instance.ResumedFrom != nil && *instance.ResumedFrom != "" {
			fmt.Printf("  Resumed from: %s\n", *instance.ResumedFrom)
		}
		if instance.StopReason != nil && !strings.EqualFold(instance.Status, "paused") {
			fmt.Printf("  Stop reason:  %s\n", stopReasonText(*instance.StopReason))
		}
		if instance.DeployedAt != "" {
			fmt.Printf("  Deployed:     %s\n", instance.DeployedAt)
		}
		fmt.Printf("  Created:      %s\n", instance.CreatedAt)
		fmt.Println()
		return nil
	},
}

// ── auto-stop ───────────────────────────────────────────────────────────────

var instancesAutoStopCmd = &cobra.Command{
	Use:   "auto-stop <name-or-id>",
	Short: "Change when a running instance stops on its own",
	Long: `Change the max runtime, idle stop, or auto-stop action of a starting or running instance.

Max runtime counts from when the instance started running, so give the total, not
extra time. A change never stops the instance sooner than 2 minutes from now. Use
off to turn a limit off; a flag you leave out keeps its value. Use
--auto-stop-action pause (with an attached volume) to pause instead of terminating.`,
	Example: `  runcrate instances auto-stop training-run --max-runtime 8h
  runcrate instances auto-stop notebook --idle-stop 30m --auto-stop-action pause
  runcrate instances auto-stop job --max-runtime off --idle-stop off`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		fields := map[string]any{}
		if cmd.Flags().Changed("max-runtime") {
			raw, _ := cmd.Flags().GetString("max-runtime")
			v, err := parseAutoStopFlag("max-runtime", raw, maxRuntimeMaxMinutes)
			if err != nil {
				return err
			}
			fields["max_runtime_minutes"] = v
		}
		if cmd.Flags().Changed("idle-stop") {
			raw, _ := cmd.Flags().GetString("idle-stop")
			v, err := parseAutoStopFlag("idle-stop", raw, idleStopMaxMinutes)
			if err != nil {
				return err
			}
			fields["idle_shutdown_minutes"] = v
		}
		if cmd.Flags().Changed("auto-stop-action") {
			raw, _ := cmd.Flags().GetString("auto-stop-action")
			action, err := parseAutoStopActionFlag(raw)
			if err != nil {
				return err
			}
			if action == "" {
				return fmt.Errorf("--auto-stop-action must be \"pause\" or \"terminate\"")
			}
			fields["auto_stop_action"] = action
		}
		if len(fields) == 0 {
			return fmt.Errorf("pass --max-runtime, --idle-stop, --auto-stop-action, or a combination")
		}

		client, err := loadClient()
		if err != nil {
			return err
		}
		id, err := resolveInstanceID(client, args[0])
		if err != nil {
			return err
		}
		instance, err := client.UpdateInstanceAutoStop(id, fields)
		if err != nil {
			return fmt.Errorf("changing auto stop: %w", err)
		}

		if jsonOutput {
			return printJSON(instance)
		}
		fmt.Println()
		fmt.Printf("  Name:         %s\n", instance.Name)
		fmt.Printf("  Max runtime:  %s\n", formatOptionalMinutes(instance.MaxRuntimeMinutes))
		fmt.Printf("  Idle stop:    %s\n", formatOptionalMinutes(instance.IdleShutdownMinutes))
		if instance.AutoStopAction != "" {
			fmt.Printf("  On auto-stop: %s\n", instance.AutoStopAction)
		}
		if instance.AutoStopAt != nil {
			fmt.Printf("  Auto stop at: %s\n", *instance.AutoStopAt)
		}
		fmt.Println()
		return nil
	},
}

// ── pause ───────────────────────────────────────────────────────────────────

func newPauseCmd() *cobra.Command {
	var localJSON bool
	cmd := &cobra.Command{
		Use:   "pause <name-or-id>",
		Short: "Pause a running instance and release the GPU ($0/hr compute)",
		Long: `Pause a running on-demand instance with an attached volume and release the GPU
($0/hr compute while paused; only storage billing continues).

On full-environment instances, your OS state and /workspace are both saved. On
volume-only instances, only /workspace is saved and files or packages outside
/workspace will not persist on resume. If /workspace exceeds the volume limit
or final sync cannot complete, pause aborts safely and leaves the GPU running.`,
		Example: "  runcrate pause train-box\n  runcrate instances pause train-box --json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			client, err := loadClient()
			if err != nil {
				return err
			}
			return runPauseWithClient(os.Stdout, client, args[0], jsonOutput || localJSON)
		},
	}
	cmd.Flags().BoolVar(&localJSON, "json", false, "Output as JSON")
	return cmd
}

// isFullEnvPause reports whether a pause response came from a full-environment
// pause (which snapshots OS state in addition to /workspace) rather than a
// volume-only pause.
func isFullEnvPause(res *api.PauseResponse) bool {
	if res == nil {
		return false
	}
	return strings.EqualFold(res.Status, "pausing") || res.SnapshotID != "" || res.EnvSnapshot != nil
}

func runPauseWithClient(out io.Writer, client *api.Client, ref string, asJSON bool) error {
	id, err := resolveInstanceID(client, ref)
	if err != nil {
		return err
	}
	if !asJSON {
		fmt.Fprintf(out, "Pausing %s...\n", ref)
	}
	res, err := client.PauseInstance(id)
	if err != nil {
		return fmt.Errorf("pausing instance: %w", err)
	}
	if asJSON {
		return printJSONTo(out, res)
	}
	if strings.EqualFold(res.Status, "pausing") {
		fmt.Fprintln(out)
		fmt.Fprintf(out, "  Instance pausing: %s\n", ref)
		fmt.Fprintf(out, "  ID:          %s\n", res.ID)
		fmt.Fprintf(out, "  Status:      %s\n", statusColor(res.Status))
		if res.PausePhase != "" {
			fmt.Fprintf(out, "  Phase:       %s\n", res.PausePhase)
		}
		fmt.Fprintf(out, "  Saved state: Full environment + /workspace\n")
		if res.WorkspaceUsedBytes != nil {
			fmt.Fprintf(out, "  Workspace:   %s\n", formatWorkspaceBytes(*res.WorkspaceUsedBytes))
		}
		if res.Storage != nil {
			fmt.Fprintf(out, "  Volume:      %s (%d GB, retained)\n", res.Storage.ID, res.Storage.SizeGB)
		}
		fmt.Fprintln(out)
		fmt.Fprintln(out, "  Saving your full environment snapshot in the background. The GPU will")
		fmt.Fprintln(out, "  be released ($0.00/hr compute) automatically once the snapshot finishes.")
		fmt.Fprintln(out)
		fmt.Fprintln(out, "  Track pause status with:")
		fmt.Fprintf(out, "    runcrate instances status %s\n", ref)
		fmt.Fprintln(out)
		fmt.Fprintln(out, "  Once paused, resume anytime with:")
		fmt.Fprintf(out, "    runcrate resume %s\n", ref)
		fmt.Fprintln(out)
		return nil
	}

	fullEnv := isFullEnvPause(res)
	fmt.Fprintln(out)
	fmt.Fprintf(out, "  Instance paused: %s\n", ref)
	fmt.Fprintf(out, "  ID:          %s\n", res.ID)
	fmt.Fprintf(out, "  Status:      %s\n", statusColor(res.Status))
	fmt.Fprintf(out, "  Compute:     $0.00/hr\n")
	if fullEnv {
		fmt.Fprintf(out, "  Saved state: Full environment + /workspace\n")
	}
	if res.WorkspaceUsedBytes != nil {
		fmt.Fprintf(out, "  Synced data: %s\n", formatWorkspaceBytes(*res.WorkspaceUsedBytes))
	}
	if res.Storage != nil {
		fmt.Fprintf(out, "  Volume:      %s (%d GB, retained)\n", res.Storage.ID, res.Storage.SizeGB)
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "  Resume anytime across any available region or GPU with:")
	fmt.Fprintf(out, "    runcrate resume %s\n", ref)
	if !fullEnv {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "  WARNING: Only /workspace was saved on this instance. Installed packages,")
		fmt.Fprintln(out, "  files, and OS changes outside /workspace will not persist when you resume.")
	}
	fmt.Fprintln(out)
	return nil
}

// ── resume ──────────────────────────────────────────────────────────────────

func printResumeOptionsTableTo(out io.Writer, label string, opts []api.ResumeOption) {
	if len(opts) == 0 {
		return
	}
	fmt.Fprintf(out, "  %s:\n", label)
	w := newTableTo(out)
	fmt.Fprintf(w, "  OPTION ID\tGPU\tLOCATION\tTYPE\t$/HR\n")
	for _, o := range opts {
		gpu := fmt.Sprintf("%dx %s", o.GPUCount, o.GPUType)
		kind := o.DeploymentType
		var tags []string
		if o.HostTier == "community" {
			tags = append(tags, "community")
		}
		if o.CapacityTier == "spot" {
			tags = append(tags, "spot")
		}
		if o.MinimumBilledMinutes != nil && *o.MinimumBilledMinutes > 0 {
			tags = append(tags, fmt.Sprintf("min %s", formatMinutes(*o.MinimumBilledMinutes)))
		}
		if len(tags) > 0 {
			kind += " (" + strings.Join(tags, ", ") + ")"
		}
		fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t$%.2f\n", o.OptionID, gpu, o.Location, kind, o.HourlyRate)
	}
	_ = w.Flush()
	fmt.Fprintln(out)
}

func decodeResumeOptionsFromDetails(raw any) []api.ResumeOption {
	if raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var opts []api.ResumeOption
	if err := json.Unmarshal(b, &opts); err != nil {
		return nil
	}
	return opts
}

type resumeOptions struct {
	optionID         string
	optionChanged    bool
	expectedRate     float64
	expectedChanged  bool
	maxPrice         float64
	maxPriceChanged  bool
	confirm          bool
	includeCommunity bool
	includeSpot      bool
	idempotencyKey   string
	asJSON           bool
}

func validateResumeOptions(o *resumeOptions) error {
	o.optionID = strings.TrimSpace(o.optionID)
	if o.optionChanged && o.optionID == "" {
		return fmt.Errorf("--option requires a non-empty option ID")
	}
	if o.expectedChanged && (math.IsNaN(o.expectedRate) || math.IsInf(o.expectedRate, 0) || o.expectedRate <= 0) {
		return fmt.Errorf("--expected-rate must be a positive number")
	}
	if o.maxPriceChanged && (math.IsNaN(o.maxPrice) || math.IsInf(o.maxPrice, 0) || o.maxPrice <= 0) {
		return fmt.Errorf("--max-price must be a positive number")
	}
	return nil
}

func resumeTierFlags(includeCommunity, includeSpot bool) string {
	var parts []string
	if includeCommunity {
		parts = append(parts, "--include-community")
	}
	if includeSpot {
		parts = append(parts, "--include-spot")
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func formatResumeVolumeLine(v api.ResumeVolumeStatus) string {
	var parts []string
	if v.SizeGB > 0 {
		parts = append(parts, fmt.Sprintf("%d GB", v.SizeGB))
	}
	if v.Status != "" {
		parts = append(parts, v.Status)
	}
	if len(parts) == 0 {
		return v.ID
	}
	return fmt.Sprintf("%s (%s)", v.ID, strings.Join(parts, ", "))
}

func selectPromptResumeOption(matches []api.ResumeOption, maxPriceChanged bool, maxPrice float64) (api.ResumeOption, bool) {
	if len(matches) == 0 {
		return api.ResumeOption{}, false
	}
	if !maxPriceChanged {
		return matches[0], true
	}
	for _, m := range matches {
		if m.HourlyRate <= maxPrice {
			return m, true
		}
	}
	return api.ResumeOption{}, false
}

func runResumeWithClient(in io.Reader, out, errOut io.Writer, client *api.Client, ref string, opts resumeOptions) error {
	if errOut == nil {
		errOut = io.Discard
	}

	id, err := resolveInstanceID(client, ref)
	if err != nil {
		return err
	}

	tierFlags := resumeTierFlags(opts.includeCommunity, opts.includeSpot)

	// Preview-first when neither --option nor --yes is passed.
	// Supports interactive [y/N] confirmation and piped confirmation (e.g. `echo y | runcrate resume <name>`).
	if opts.optionID == "" && !opts.confirm {
		quote, err := client.GetResumeOptions(id, opts.includeCommunity, opts.includeSpot)
		if err != nil {
			return fmt.Errorf("checking resume options: %w", err)
		}
		if opts.asJSON {
			return printJSONTo(out, quote)
		}
		fmt.Fprintln(out)
		fmt.Fprintf(out, "  Paused instance: %s (%s)\n", quote.Name, quote.InstanceID)
		if quote.Volume.ID != "" {
			fmt.Fprintf(out, "  Volume:          %s\n", formatResumeVolumeLine(quote.Volume))
		}
		if !quote.Volume.Attachable && quote.Volume.Error != "" {
			fmt.Fprintf(out, "  Volume blocked:  %s\n", quote.Volume.Error)
		}
		if quote.Incomplete {
			fmt.Fprintln(out, "  Note:            Some regions did not respond in time; more options may appear on retry.")
		}
		fmt.Fprintln(out)
		if quote.OutOfStock {
			fmt.Fprintln(out, "  Exact GPU is currently out of stock. Pick an alternative below or stay paused at $0/hr:")
			fmt.Fprintln(out)
		} else {
			printResumeOptionsTableTo(out, "Exact GPU matches", quote.ExactMatches)
		}
		printResumeOptionsTableTo(out, "Cross-GPU alternatives", quote.Alternatives)

		volumeOK := quote.Volume.Attachable || quote.Volume == (api.ResumeVolumeStatus{})
		top, hasPromptOption := selectPromptResumeOption(quote.ExactMatches, opts.maxPriceChanged, opts.maxPrice)
		if !volumeOK {
			fmt.Fprintln(out, "  Resolve the volume issue above before resuming. Your instance remains paused at $0.00/hr.")
		} else if !quote.OutOfStock && hasPromptOption {
			exactFlags := resumeTierFlags(opts.includeCommunity || top.HostTier == "community", opts.includeSpot || top.CapacityTier == "spot")
			rateStr := strconv.FormatFloat(top.HourlyRate, 'f', -1, 64)
			maxPriceFlag := ""
			if opts.maxPriceChanged {
				maxPriceFlag = " --max-price " + strconv.FormatFloat(opts.maxPrice, 'f', -1, 64)
			}
			fmt.Fprintf(out, "  Resume on cheapest exact match ($%.2f/hr in %s):\n", top.HourlyRate, top.Location)
			fmt.Fprintf(out, "    runcrate resume %s --yes --expected-rate %s%s%s\n", ref, rateStr, maxPriceFlag, exactFlags)
		} else if !quote.OutOfStock && opts.maxPriceChanged && len(quote.ExactMatches) > 0 {
			fmt.Fprintf(out, "  No exact match is within your $%.2f/hr --max-price cap. Instance remains paused at $0.00/hr.\n", opts.maxPrice)
		} else if len(quote.Alternatives) > 0 {
			fmt.Fprintln(out, "  Resume on an alternative GPU:")
			fmt.Fprintf(out, "    runcrate resume %s --option <option-id>%s\n", ref, tierFlags)
		} else {
			fmt.Fprintln(out, "  No compatible GPUs available right now. Your instance remains paused at $0/hr.")
		}
		fmt.Fprintln(out)

		if quote.OutOfStock || !hasPromptOption || !volumeOK || in == nil {
			return nil
		}

		gpuLabel := fmt.Sprintf("%dx %s", top.GPUCount, top.GPUType)
		if top.GPUCount <= 0 {
			gpuLabel = top.GPUType
		}
		prompt := fmt.Sprintf("  Resume on %s ($%.2f/hr in %s)? [y/N] ", gpuLabel, top.HourlyRate, top.Location)
		confirmed, confirmErr := confirm(in, errOut, prompt)
		if confirmErr != nil {
			if errors.Is(confirmErr, io.EOF) {
				return nil
			}
			return fmt.Errorf("reading confirmation: %w", confirmErr)
		}
		if !confirmed {
			fmt.Fprintln(out)
			fmt.Fprintln(out, "  Instance remains paused at $0.00/hr.")
			fmt.Fprintln(out)
			return nil
		}

		opts.confirm = true
		if !opts.expectedChanged && top.HourlyRate > 0 {
			opts.expectedRate = top.HourlyRate
			opts.expectedChanged = true
		}
		opts.includeCommunity = opts.includeCommunity || top.HostTier == "community"
		opts.includeSpot = opts.includeSpot || top.CapacityTier == "spot"
		tierFlags = resumeTierFlags(opts.includeCommunity, opts.includeSpot)
	}

	req := api.ResumeRequest{
		OptionID:         opts.optionID,
		Confirm:          opts.confirm || opts.optionID != "",
		IncludeCommunity: opts.includeCommunity,
		IncludeSpot:      opts.includeSpot,
	}
	if opts.expectedChanged {
		v := opts.expectedRate
		req.ExpectedHourlyRate = &v
	}
	if opts.maxPriceChanged {
		v := opts.maxPrice
		req.MaxHourlyRate = &v
	}

	res, err := client.ResumeInstance(id, req, opts.idempotencyKey)
	if err != nil {
		if api.IsBudgetReached(err) {
			return errors.New(budgetReachedMessage)
		}
		var apiErr *api.APIError
		if !opts.asJSON && errors.As(err, &apiErr) {
			code := strings.ToUpper(apiErr.Code)
			if code == "OUT_OF_STOCK" || code == "OPTION_UNAVAILABLE" || code == "PRICE_CHANGED" {
				exacts := decodeResumeOptionsFromDetails(apiErr.Details["exact_matches"])
				alts := decodeResumeOptionsFromDetails(apiErr.Details["alternatives"])
				if len(exacts) > 0 || len(alts) > 0 {
					fmt.Fprintln(out)
					fmt.Fprintf(out, "  %s\n\n", apiErr.Message)
					printResumeOptionsTableTo(out, "Live exact GPU matches", exacts)
					printResumeOptionsTableTo(out, "Available cross-GPU alternatives", alts)
					fmt.Fprintf(out, "  To resume on one of these options, run:\n    runcrate resume %s --option <option-id>%s\n\n", ref, tierFlags)
				}
			}
		}
		return fmt.Errorf("resuming instance: %w", err)
	}

	if opts.asJSON {
		return printJSONTo(out, res)
	}
	if res.Preview {
		fmt.Fprintln(out)
		if res.Message != "" {
			fmt.Fprintf(out, "  %s\n\n", res.Message)
		}
		printResumeOptionsTableTo(out, "Exact GPU matches", res.ExactMatches)
		printResumeOptionsTableTo(out, "Cross-GPU alternatives", res.Alternatives)
		return nil
	}

	gpu := res.GPUType
	if res.GPUCount > 1 {
		gpu = fmt.Sprintf("%dx %s", res.GPUCount, res.GPUType)
	}
	fmt.Fprintln(out)
	fmt.Fprintf(out, "  Instance resuming: %s (%s)\n", res.Name, gpu)
	fmt.Fprintf(out, "  New ID:       %s\n", res.ID)
	fmt.Fprintf(out, "  Resumed from: %s\n", res.ResumedFrom)
	fmt.Fprintf(out, "  Location:     %s\n", res.Location)
	fmt.Fprintf(out, "  Cost:         $%.2f/hr\n", res.CostPerHour)
	if res.StorageID != "" {
		fmt.Fprintf(out, "  Volume:       %s, at /workspace\n", res.StorageID)
	}
	fmt.Fprintln(out)
	fmt.Fprintf(out, "  Track boot status: runcrate instances status %s\n", res.ID)
	fmt.Fprintln(out)
	return nil
}

func newResumeCmd() *cobra.Command {
	var localJSON bool
	cmd := &cobra.Command{
		Use:   "resume <name-or-id>",
		Short: "Resume a paused instance on a live GPU with its volume attached",
		Long: `Resume a paused instance across any region or GPU with its volume attached.

Without --yes or --option, prints live availability and hourly pricing and prompts
to confirm resuming on the cheapest exact match (works interactively or with
'echo y | runcrate resume <name>'). Never silently swaps GPU types: if your exact
GPU is sold out, live cross-GPU alternatives are shown so you can pick one
explicitly with --option <option-id>.`,
		Example: `  runcrate resume train-box
  echo y | runcrate resume train-box
  runcrate resume train-box --yes
  runcrate resume train-box --yes --max-price 2.80
  runcrate resume train-box --option <option-id> --expected-rate 2.49`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			optionID, _ := cmd.Flags().GetString("option")
			expectedRate, _ := cmd.Flags().GetFloat64("expected-rate")
			maxPrice, _ := cmd.Flags().GetFloat64("max-price")
			confirm, _ := cmd.Flags().GetBool("yes")
			includeCommunity, _ := cmd.Flags().GetBool("include-community")
			includeSpot, _ := cmd.Flags().GetBool("include-spot")
			idempotencyKey, _ := cmd.Flags().GetString("idempotency-key")

			opts := resumeOptions{
				optionID:         optionID,
				optionChanged:    cmd.Flags().Changed("option"),
				expectedRate:     expectedRate,
				expectedChanged:  cmd.Flags().Changed("expected-rate"),
				maxPrice:         maxPrice,
				maxPriceChanged:  cmd.Flags().Changed("max-price"),
				confirm:          confirm,
				includeCommunity: includeCommunity,
				includeSpot:      includeSpot,
				idempotencyKey:   idempotencyKey,
				asJSON:           jsonOutput || localJSON,
			}
			if err := validateResumeOptions(&opts); err != nil {
				return err
			}
			cmd.SilenceUsage = true

			client, err := loadClient()
			if err != nil {
				return err
			}
			return runResumeWithClient(os.Stdin, os.Stdout, os.Stderr, client, args[0], opts)
		},
	}
	cmd.Flags().String("option", "", "Explicit option_id from 'runcrate resume <name>' (including cross-GPU alternatives)")
	cmd.Flags().Float64("expected-rate", 0, "Expected $/hr rate; refuses launch if live price rose more than 2%")
	cmd.Flags().Float64("max-price", 0, "Maximum $/hr price cap; keeps instance paused if live price is higher")
	cmd.Flags().BoolP("yes", "y", false, "Confirm resuming on the cheapest exact-match GPU without preview")
	cmd.Flags().Bool("include-community", false, "Include community host options")
	cmd.Flags().Bool("include-spot", false, "Include spot options")
	cmd.Flags().String("idempotency-key", "", "Idempotency key to prevent duplicate resumes on retry")
	cmd.Flags().BoolVar(&localJSON, "json", false, "Output as JSON")
	return cmd
}

// ── status ──────────────────────────────────────────────────────────────────

var instancesStatusCmd = &cobra.Command{
	Use:   "status <name-or-id>",
	Short: "Check live instance status",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := loadClient()
		if err != nil {
			return err
		}

		id, err := resolveInstanceID(client, args[0])
		if err != nil {
			return err
		}

		status, err := client.GetInstanceStatus(id)
		if err != nil {
			return fmt.Errorf("fetching status: %w", err)
		}

		if jsonOutput {
			return printJSON(status)
		}

		fmt.Printf("  ID:      %s\n", status.ID)
		fmt.Printf("  Status:  %s\n", statusColor(status.Status))
		if status.IP != "" {
			fmt.Printf("  IP:      %s\n", status.IP)
		}
		return nil
	},
}

// ── delete ──────────────────────────────────────────────────────────────────

var instancesDeleteCmd = &cobra.Command{
	Use:     "delete <name-or-id>",
	Aliases: []string{"rm"},
	Short:   "Terminate an instance",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := loadClient()
		if err != nil {
			return err
		}

		id, err := resolveInstanceID(client, args[0])
		if err != nil {
			return err
		}

		fmt.Printf("Terminating instance %s...\n", args[0])
		if err := client.DeleteInstance(id); err != nil {
			return fmt.Errorf("deleting instance: %w", err)
		}

		fmt.Println("Instance terminated.")
		return nil
	},
}

// resolveInstanceID resolves a name or ID to an instance UUID.
func resolveInstanceID(client *api.Client, ref string) (string, error) {
	// Try direct ID lookup first
	inst, err := client.GetInstance(ref)
	if err == nil {
		return inst.ID, nil
	}

	// Fall back to name search
	instances, listErr := client.ListInstances("")
	if listErr != nil {
		return "", fmt.Errorf("fetching instances: %w", listErr)
	}

	var matches []api.Instance
	for _, inst := range instances {
		if strings.EqualFold(inst.Name, ref) {
			matches = append(matches, inst)
		}
	}

	if len(matches) == 0 {
		return "", fmt.Errorf("instance %q not found", ref)
	}
	if len(matches) > 1 {
		fmt.Printf("Multiple instances named %q found:\n", ref)
		for _, m := range matches {
			fmt.Printf("  %s  %s  %s\n", m.ID, statusColor(m.Status), m.GPUType)
		}
		return "", fmt.Errorf("use the instance ID instead of the name")
	}

	return matches[0].ID, nil
}

// isActiveInstance returns true if the instance is not terminated/failed.
func isActiveInstance(status string) bool {
	s := strings.ToLower(status)
	return s != "terminated" && s != "failed"
}

// ── init ────────────────────────────────────────────────────────────────────

func init() {
	// Global --json flag on parent
	instancesCmd.PersistentFlags().BoolVar(&jsonOutput, "json", false, "Output as JSON")

	// list
	instancesListCmd.Flags().String("search", "", "Filter instances by name")
	instancesListCmd.Flags().BoolP("quiet", "q", false, "Only show instance IDs")

	// types
	instancesTypesCmd.Flags().String("gpu", "", "Filter by GPU type (e.g., A100 or A100:4)")
	instancesTypesCmd.Flags().String("region", "", "Filter by region (e.g., us-east)")
	instancesTypesCmd.Flags().Int("gpu-count", 0, "Filter by GPU count")

	// create
	instancesCreateCmd.Flags().String("name", "", "Instance name (required)")
	instancesCreateCmd.Flags().String("gpu", "", "GPU type (e.g., H100 or H100:2 for multi-GPU)")
	instancesCreateCmd.Flags().Int("gpu-count", 1, "Number of GPUs (alternative to colon syntax)")
	instancesCreateCmd.Flags().String("region", "", "Preferred region")
	instancesCreateCmd.Flags().String("template", "", "OS template")
	instancesCreateCmd.Flags().String("volume", "", "Storage volume ID to attach, from 'runcrate volumes list'; its files are at /workspace")
	instancesCreateCmd.Flags().String("max-runtime", "",
		"Stop the instance automatically after this long, 5m to 168h (e.g. 4h). Recommended for unattended work")
	instancesCreateCmd.Flags().String("auto-stop-action", "",
		"Action when max-runtime or idle-stop triggers: pause (requires --volume) or terminate")
	addInstanceOnlyFlags(instancesCreateCmd)

	// auto-stop
	instancesAutoStopCmd.Flags().String("max-runtime", "",
		"Total time the instance may run, counted from when it started, 5m to 168h (e.g. 8h), or off")
	instancesAutoStopCmd.Flags().String("idle-stop", "",
		"Stop after this long with GPU use under 5% and nobody connected, 5m to 24h (e.g. 30m), or off")
	instancesAutoStopCmd.Flags().String("auto-stop-action", "",
		"Action when auto-stop triggers: pause (requires an attached volume) or terminate")

	// Wire subcommands
	instancesCmd.AddCommand(instancesListCmd)
	instancesCmd.AddCommand(instancesTypesCmd)
	instancesCmd.AddCommand(instancesCreateCmd)
	instancesCmd.AddCommand(instancesInfoCmd)
	instancesCmd.AddCommand(instancesAutoStopCmd)
	instancesCmd.AddCommand(newPauseCmd())
	instancesCmd.AddCommand(newResumeCmd())
	instancesCmd.AddCommand(instancesStatusCmd)
	instancesCmd.AddCommand(instancesDeleteCmd)
	rootCmd.AddCommand(instancesCmd)
	rootCmd.AddCommand(newPauseCmd())
	rootCmd.AddCommand(newResumeCmd())
}
