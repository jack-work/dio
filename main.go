package main

import (
	"bufio"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/gluck/dio/api"
	"github.com/gluck/dio/pipewire"
	"github.com/gluck/dio/player"
)

var (
	p              *player.Player
	stations       []api.Station
	moduleIndex    string       // pactl module index for cleanup
	routing        bool         // whether PipeWire routing is active
	currentStation *api.Station // track what's playing so we can restart on reroute
)

func main() {
	// Check for ffplay
	var err error

	// Check PipeWire tools
	if err := pipewire.CheckTools(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
		fmt.Fprintf(os.Stderr, "Volume and routing commands will not work.\n\n")
	}

	// Create player — start without routing, user can enable with 'route'
	p, err = player.New("")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Cleanup on exit
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigs
		cleanup()
		os.Exit(0)
	}()

	scanner := bufio.NewScanner(os.Stdin)

	fmt.Println("📻 dio — internet radio")
	fmt.Println()
	printHelp()

	for {
		np := p.NowPlaying()
		if np != "" {
			fmt.Printf("\n♪ %s", np)
			if routing {
				fmt.Printf("  [routed]")
			}
			fmt.Println()
		}
		fmt.Print("\ndio> ")

		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		parts := strings.SplitN(line, " ", 2)
		cmd := strings.ToLower(parts[0])
		arg := ""
		if len(parts) > 1 {
			arg = strings.TrimSpace(parts[1])
		}

		switch cmd {
		case "search", "s":
			if arg == "" {
				fmt.Println("Usage: search <query>")
				continue
			}
			stations, err = api.Search(arg, 20)
			if err != nil {
				fmt.Printf("Error: %v\n", err)
				continue
			}
			printStations(stations)

		case "top", "t":
			stations, err = api.TopVoted(20)
			if err != nil {
				fmt.Printf("Error: %v\n", err)
				continue
			}
			printStations(stations)

		case "genre", "g":
			if arg == "" {
				fmt.Println("Usage: genre <tag>")
				continue
			}
			stations, err = api.ByTag(arg, 20)
			if err != nil {
				fmt.Printf("Error: %v\n", err)
				continue
			}
			printStations(stations)

		case "country", "c":
			if arg == "" {
				fmt.Println("Usage: country <name>")
				continue
			}
			stations, err = api.ByCountry(arg, 20)
			if err != nil {
				fmt.Printf("Error: %v\n", err)
				continue
			}
			printStations(stations)

		case "play", "p":
			if arg == "" {
				fmt.Println("Usage: play <number>")
				continue
			}
			playStation(arg)

		case "stop", "x":
			p.Stop()
			currentStation = nil
			fmt.Println("⏹ Stopped")

		// --- Routing commands ---
		case "route":
			setupRouting()

		case "unroute":
			teardownRouting()

		case "vol":
			handleVolume(arg)

		case "help", "h", "?":
			printHelp()

		case "quit", "q":
			cleanup()
			fmt.Println("Bye!")
			os.Exit(0)

		default:
			if n, err := strconv.Atoi(cmd); err == nil && n >= 1 && n <= len(stations) {
				playStation(cmd)
			} else {
				fmt.Printf("Unknown command: %s (type 'help')\n", cmd)
			}
		}
	}

	cleanup()
}

func playStation(arg string) {
	n, err := strconv.Atoi(arg)
	if err != nil || n < 1 || n > len(stations) {
		fmt.Printf("Invalid selection. Pick 1-%d\n", len(stations))
		return
	}
	st := stations[n-1]
	fmt.Printf("▶ Playing: %s [%s %dkbps] (%s)\n", st.Name, st.Codec, st.Bitrate, st.Country)
	fmt.Printf("  Stream:  %s\n", st.URL)
	if err := p.Play(st.Name, st.URL); err != nil {
		fmt.Printf("Error: %v\n", err)
		return
	}
	currentStation = &st
}

func resumePlayback() {
	if currentStation == nil {
		return
	}
	fmt.Printf("▶ Resuming: %s [%s %dkbps] (%s)\n", currentStation.Name, currentStation.Codec, currentStation.Bitrate, currentStation.Country)
	if err := p.Play(currentStation.Name, currentStation.URL); err != nil {
		fmt.Printf("Error resuming: %v\n", err)
	}
}

func setupRouting() {
	if routing {
		fmt.Println("Already routed. Use 'unroute' first to reset.")
		return
	}

	fmt.Println("🔧 Creating virtual sink...")
	var err error
	moduleIndex, err = pipewire.CreateSink()
	if err != nil {
		fmt.Printf("Error: %v\n", err)
		return
	}

	fmt.Println("🔗 Linking to speakers...")
	if err := pipewire.LinkToSpeakers(); err != nil {
		fmt.Printf("Error: %v\n", err)
		fmt.Println("   Sink created but speaker link failed. Use 'unroute' to clean up.")
		return
	}

	fmt.Println("✅ OBS source 'Dio_Radio_Stream' is now available.")
	fmt.Println("   In OBS: Add Audio Input Capture (PulseAudio) → select 'Dio_Radio_Stream'")

	// Recreate player targeting the virtual sink, resume if something was playing
	wasPlaying := currentStation != nil
	p.Stop()
	p, err = player.New(pipewire.SinkName())
	if err != nil {
		fmt.Printf("Error recreating player: %v\n", err)
		return
	}

	routing = true
	fmt.Println("✅ Routing active! Audio → dio_radio → speakers + OBS")
	fmt.Println("   Use 'vol' to control volume levels.")

	if wasPlaying {
		resumePlayback()
	}
}

func teardownRouting() {
	if !routing {
		fmt.Println("Not currently routed.")
		return
	}

	wasPlaying := currentStation != nil
	p.Stop()
	pipewire.DestroySink(moduleIndex)
	moduleIndex = ""

	var err error
	p, err = player.New("")
	if err != nil {
		fmt.Printf("Error recreating player: %v\n", err)
		return
	}

	routing = false
	fmt.Println("🔌 Routing removed. Audio goes directly to speakers.")

	if wasPlaying {
		resumePlayback()
	}
}

func handleVolume(arg string) {
	if arg == "" {
		// Show current volumes
		if routing {
			v, err := pipewire.GetSinkVolume()
			if err != nil {
				fmt.Printf("  Radio volume: error (%v)\n", err)
			} else {
				fmt.Printf("  Radio volume:   %3.0f%% %s\n", v*100, volumeBar(v))
			}
		}
		sv, err := pipewire.GetSpeakerVolume()
		if err != nil {
			fmt.Printf("  Speaker volume: error (%v)\n", err)
		} else {
			fmt.Printf("  Speaker volume: %3.0f%% %s\n", sv*100, volumeBar(sv))
		}
		fmt.Println()
		fmt.Println("  Usage: vol radio <0-150>   Set radio→OBS volume")
		fmt.Println("         vol speaker <0-150>  Set speaker volume")
		return
	}

	parts := strings.SplitN(arg, " ", 2)
	if len(parts) != 2 {
		fmt.Println("Usage: vol radio <0-150> | vol speaker <0-150>")
		return
	}

	target := strings.ToLower(parts[0])
	pct, err := strconv.ParseFloat(parts[1], 64)
	if err != nil {
		fmt.Println("Volume must be a number (0-150, as percentage)")
		return
	}
	vol := pct / 100.0

	switch target {
	case "radio", "r":
		if !routing {
			fmt.Println("Not routed. Use 'route' first to enable the virtual sink.")
			return
		}
		if err := pipewire.SetSinkVolume(vol); err != nil {
			fmt.Printf("Error: %v\n", err)
			return
		}
		fmt.Printf("  Radio volume:   %3.0f%% %s\n", pct, volumeBar(vol))

	case "speaker", "speakers", "s":
		if err := pipewire.SetSpeakerVolume(vol); err != nil {
			fmt.Printf("Error: %v\n", err)
			return
		}
		fmt.Printf("  Speaker volume: %3.0f%% %s\n", pct, volumeBar(vol))

	default:
		fmt.Println("Usage: vol radio <0-150> | vol speaker <0-150>")
	}
}

func volumeBar(vol float64) string {
	filled := int(vol * 20)
	if filled > 30 {
		filled = 30
	}
	return "[" + strings.Repeat("█", filled) + strings.Repeat("░", 20-min(filled, 20)) + "]"
}

func cleanup() {
	if p != nil {
		p.Stop()
	}
	if moduleIndex != "" {
		pipewire.DestroySink(moduleIndex)
	}
}

func printStations(stations []api.Station) {
	if len(stations) == 0 {
		fmt.Println("No stations found.")
		return
	}
	fmt.Println()
	for i, s := range stations {
		name := s.Name
		if len(name) > 40 {
			name = name[:37] + "..."
		}
		fmt.Printf("  %2d. %-40s  %3s %4dkbps  %s\n", i+1, name, s.Codec, s.Bitrate, s.Country)
	}
	fmt.Printf("\nType a number (1-%d) or 'play <number>' to listen.\n", len(stations))
}

func printHelp() {
	fmt.Println("Commands:")
	fmt.Println("  search <query>    (s)  Search stations by name")
	fmt.Println("  top               (t)  Show top-voted stations")
	fmt.Println("  genre <tag>       (g)  Browse by genre (jazz, rock, classical...)")
	fmt.Println("  country <name>    (c)  Browse by country")
	fmt.Println("  play <number>     (p)  Play station from last listing")
	fmt.Println("  <number>               Shortcut: just type a number to play")
	fmt.Println("  stop              (x)  Stop playback")
	fmt.Println()
	fmt.Println("  route                  Set up PipeWire routing (speakers + OBS)")
	fmt.Println("  unroute                Remove PipeWire routing")
	fmt.Println("  vol                    Show current volume levels")
	fmt.Println("  vol radio <0-150>      Set radio/OBS stream volume")
	fmt.Println("  vol speaker <0-150>    Set speaker/headphone volume")
	fmt.Println()
	fmt.Println("  help              (h)  Show this help")
	fmt.Println("  quit              (q)  Exit")
}
