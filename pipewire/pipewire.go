// Package pipewire manages virtual sinks, loopbacks, and volume via PipeWire CLI tools.
package pipewire

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

const sinkName = "dio_radio"
const sourceName = "dio_radio_mic"

// Setup creates the virtual sink and loopback links to speakers and OBS.
// Returns a teardown function, or an error.
type Route struct {
	Name      string // display name
	InputFL   string // pw-link input port FL
	InputFR   string // pw-link input port FR
	WpctlID   int   // wpctl node ID for volume (0 if unknown / use sink volume)
}

// CheckTools verifies pw-link, wpctl, and pactl are available.
func CheckTools() error {
	for _, tool := range []string{"pw-link", "wpctl", "pactl"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("%s not found in PATH — install pipewire/wireplumber", tool)
		}
	}
	return nil
}

// CreateSink creates a null audio sink and a remap source (for OBS visibility).
// Returns the module indices (comma-separated: "sinkmod,sourcemod"), or an error.
func CreateSink() (moduleIndex string, err error) {
	// Remove any leftover sink first
	DestroySinkByName()

	// Step 1: null sink — ffplay sends audio here
	sinkOut, err := run("pactl", "load-module", "module-null-sink",
		fmt.Sprintf("sink_name=%s", sinkName),
		fmt.Sprintf("sink_properties=device.description=\"Dio_Radio\""),
		"channel_map=front-left,front-right",
	)
	if err != nil {
		return "", fmt.Errorf("failed to create sink: %w (%s)", err, sinkOut)
	}
	sinkMod := strings.TrimSpace(sinkOut)

	// Step 2: remap source from the sink's monitor — OBS sees this as a mic/input
	srcOut, err := run("pactl", "load-module", "module-remap-source",
		fmt.Sprintf("master=%s.monitor", sinkName),
		fmt.Sprintf("source_name=%s", sourceName),
		fmt.Sprintf("source_properties=device.description=\"Dio_Radio_Stream\""),
	)
	if err != nil {
		// Sink was created but source failed — clean up sink
		_, _ = run("pactl", "unload-module", sinkMod)
		return "", fmt.Errorf("failed to create remap source: %w (%s)", err, srcOut)
	}
	srcMod := strings.TrimSpace(srcOut)

	return sinkMod + "," + srcMod, nil
}

// DestroySink removes the sink and source by pactl module indices (comma-separated).
func DestroySink(moduleIndex string) {
	if moduleIndex == "" {
		return
	}
	for _, mod := range strings.Split(moduleIndex, ",") {
		mod = strings.TrimSpace(mod)
		if mod != "" {
			_, _ = run("pactl", "unload-module", mod)
		}
	}
}

// DestroySinkByName tries to remove any existing dio_radio sink and source.
func DestroySinkByName() {
	// Find module indices by listing and grepping — best effort
	out, err := run("pactl", "list", "short", "modules")
	if err != nil {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, sinkName) || strings.Contains(line, sourceName) {
			fields := strings.Fields(line)
			if len(fields) > 0 {
				_, _ = run("pactl", "unload-module", fields[0])
			}
		}
	}
}

// LinkToSpeakers creates pw-link connections from the dio sink monitor to the default speakers.
func LinkToSpeakers() error {
	// Find default sink ports
	defaultPorts, err := findDefaultSinkPorts()
	if err != nil {
		return fmt.Errorf("cannot find default speaker ports: %w", err)
	}
	monitorFL := sinkName + ":monitor_FL"
	monitorFR := sinkName + ":monitor_FR"

	if err := link(monitorFL, defaultPorts[0]); err != nil {
		return fmt.Errorf("failed to link FL to speakers: %w", err)
	}
	if err := link(monitorFR, defaultPorts[1]); err != nil {
		return fmt.Errorf("failed to link FR to speakers: %w", err)
	}
	return nil
}

// LinkToOBS creates pw-link connections from the dio sink monitor to OBS input ports.
func LinkToOBS() error {
	monitorFL := sinkName + ":monitor_FL"
	monitorFR := sinkName + ":monitor_FR"

	// Try uppercase "OBS" first (Application Audio Capture), then lowercase "obs"
	obsFL, obsFR, err := findOBSPorts()
	if err != nil {
		return fmt.Errorf("cannot find OBS input ports: %w", err)
	}

	if err := link(monitorFL, obsFL); err != nil {
		return fmt.Errorf("failed to link FL to OBS: %w", err)
	}
	if err := link(monitorFR, obsFR); err != nil {
		return fmt.Errorf("failed to link FR to OBS: %w", err)
	}
	return nil
}

// GetSinkVolume returns the current volume of the dio sink (0.0 - 1.0+).
func GetSinkVolume() (float64, error) {
	id, err := getSinkWpctlID()
	if err != nil {
		return 0, err
	}
	out, err := run("wpctl", "get-volume", strconv.Itoa(id))
	if err != nil {
		return 0, err
	}
	// Output: "Volume: 0.75"
	parts := strings.Fields(strings.TrimSpace(out))
	if len(parts) < 2 {
		return 0, fmt.Errorf("unexpected wpctl output: %s", out)
	}
	return strconv.ParseFloat(parts[1], 64)
}

// SetSinkVolume sets the volume of the dio sink (0.0 - 1.5).
func SetSinkVolume(vol float64) error {
	if vol < 0 {
		vol = 0
	}
	if vol > 1.5 {
		vol = 1.5
	}
	id, err := getSinkWpctlID()
	if err != nil {
		return err
	}
	_, err = run("wpctl", "set-volume", strconv.Itoa(id), fmt.Sprintf("%.2f", vol))
	return err
}

// SetSpeakerVolume sets the default sink (speaker) volume.
func SetSpeakerVolume(vol float64) error {
	if vol < 0 {
		vol = 0
	}
	if vol > 1.5 {
		vol = 1.5
	}
	_, err := run("wpctl", "set-volume", "@DEFAULT_AUDIO_SINK@", fmt.Sprintf("%.2f", vol))
	return err
}

// GetSpeakerVolume returns the default sink (speaker) volume.
func GetSpeakerVolume() (float64, error) {
	out, err := run("wpctl", "get-volume", "@DEFAULT_AUDIO_SINK@")
	if err != nil {
		return 0, err
	}
	parts := strings.Fields(strings.TrimSpace(out))
	if len(parts) < 2 {
		return 0, fmt.Errorf("unexpected wpctl output: %s", out)
	}
	return strconv.ParseFloat(parts[1], 64)
}

// SinkName returns the PipeWire node name of the virtual sink.
func SinkName() string {
	return sinkName
}

// --- internal helpers ---

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

func link(output, input string) error {
	_, err := run("pw-link", output, input)
	return err
}

func findDefaultSinkPorts() ([]string, error) {
	// Get default sink node.name from wpctl inspect
	out, err := run("wpctl", "inspect", "@DEFAULT_AUDIO_SINK@")
	if err != nil {
		return nil, err
	}

	var nodeName string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		// strip leading "* " marker
		line = strings.TrimPrefix(line, "* ")
		if strings.HasPrefix(line, "node.name") {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 {
				nodeName = strings.TrimSpace(parts[1])
				nodeName = strings.Trim(nodeName, "\"")
			}
		}
	}
	if nodeName == "" {
		return nil, fmt.Errorf("could not determine default sink node.name")
	}

	// Find input ports for this node
	portsOut, err := run("pw-link", "-i")
	if err != nil {
		return nil, err
	}

	var fl, fr string
	for _, line := range strings.Split(portsOut, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, nodeName+":playback_FL") {
			fl = line
		}
		if strings.HasPrefix(line, nodeName+":playback_FR") {
			fr = line
		}
	}
	if fl == "" || fr == "" {
		return nil, fmt.Errorf("could not find playback ports for %s (found FL=%q FR=%q)", nodeName, fl, fr)
	}
	return []string{fl, fr}, nil
}

func findOBSPorts() (string, string, error) {
	portsOut, err := run("pw-link", "-i")
	if err != nil {
		return "", "", err
	}

	var fl, fr string
	for _, line := range strings.Split(portsOut, "\n") {
		line = strings.TrimSpace(line)
		// Prefer uppercase OBS (main app audio)
		if strings.HasPrefix(line, "OBS:input_FL") && fl == "" {
			fl = line
		}
		if strings.HasPrefix(line, "OBS:input_FR") && fr == "" {
			fr = line
		}
	}
	if fl == "" || fr == "" {
		return "", "", fmt.Errorf("OBS input ports not found — is OBS running?")
	}
	return fl, fr, nil
}

func getSinkWpctlID() (int, error) {
	out, err := run("wpctl", "status")
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, sinkName) {
			// Line like: "│     185. dio_radio Audio/Sink sink           [vol: 1.00]"
			line = strings.TrimSpace(line)
			// Strip leading "│" and whitespace
			for _, prefix := range []string{"│", "├", "└", "*"} {
				line = strings.TrimLeft(line, prefix)
			}
			line = strings.TrimSpace(line)
			// Now starts with "185. dio_radio ..."
			dotIdx := strings.Index(line, ".")
			if dotIdx > 0 {
				return strconv.Atoi(strings.TrimSpace(line[:dotIdx]))
			}
		}
	}
	return 0, fmt.Errorf("dio_radio sink not found in wpctl status")
}
