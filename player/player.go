package player

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
)

// Player manages an ffplay subprocess for audio streaming.
type Player struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	station string
	sink    string // PipeWire sink name to target (empty = default)
}

// New creates a new Player. Returns an error if ffplay is not found.
func New(sink string) (*Player, error) {
	if _, err := exec.LookPath("ffplay"); err != nil {
		return nil, fmt.Errorf("ffplay not found in PATH. Install ffmpeg:\n  Ubuntu/Debian: sudo apt install ffmpeg\n  macOS: brew install ffmpeg\n  Nix: nix-env -iA nixpkgs.ffmpeg")
	}
	return &Player{sink: sink}, nil
}

// Play starts streaming the given URL. Stops any existing playback first.
func (p *Player) Play(stationName, streamURL string) error {
	p.Stop()

	p.mu.Lock()
	defer p.mu.Unlock()

	p.cmd = exec.Command("ffplay", "-nodisp", "-loglevel", "quiet", "-infbuf", "-autoexit", streamURL)
	p.cmd.Stdout = nil
	p.cmd.Stderr = os.Stderr

	// Route to specific PipeWire sink if configured
	if p.sink != "" {
		p.cmd.Env = append(os.Environ(), "PIPEWIRE_NODE="+p.sink)
	}

	p.station = stationName

	if err := p.cmd.Start(); err != nil {
		p.cmd = nil
		return fmt.Errorf("failed to start ffplay: %w", err)
	}

	// reap the process in background
	go func() {
		_ = p.cmd.Wait()
	}()

	return nil
}

// Stop stops the current playback.
func (p *Player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		p.cmd = nil
		p.station = ""
	}
}

// NowPlaying returns the currently playing station name, or empty string.
func (p *Player) NowPlaying() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd != nil && p.cmd.Process != nil {
		return p.station
	}
	return ""
}

// IsPlaying returns whether audio is currently playing.
func (p *Player) IsPlaying() bool {
	return p.NowPlaying() != ""
}
