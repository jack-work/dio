package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const baseURL = "https://de1.api.radio-browser.info"

var httpClient = &http.Client{Timeout: 10 * time.Second}

type Station struct {
	ID         string `json:"stationuuid"`
	Name       string `json:"name"`
	URL        string `json:"url_resolved"`
	Homepage   string `json:"homepage"`
	Country    string `json:"country"`
	Language   string `json:"language"`
	Tags       string `json:"tags"`
	Codec      string `json:"codec"`
	Bitrate    int    `json:"bitrate"`
	Votes      int    `json:"votes"`
	ClickCount int    `json:"clickcount"`
	LastCheckOK int   `json:"lastcheckok"`
}

func doGet(path string) ([]byte, error) {
	req, err := http.NewRequest("GET", baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "dio/1.0")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("API returned %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func parseStations(data []byte) ([]Station, error) {
	var stations []Station
	if err := json.Unmarshal(data, &stations); err != nil {
		return nil, err
	}
	// filter out stations that failed their last check
	var alive []Station
	for _, s := range stations {
		if s.LastCheckOK == 1 && s.URL != "" {
			alive = append(alive, s)
		}
	}
	return alive, nil
}

// Search searches stations by name.
func Search(query string, limit int) ([]Station, error) {
	path := fmt.Sprintf("/json/stations/search?name=%s&limit=%d&order=votes&reverse=true",
		url.QueryEscape(query), limit)
	data, err := doGet(path)
	if err != nil {
		return nil, err
	}
	return parseStations(data)
}

// TopVoted returns the top-voted stations.
func TopVoted(limit int) ([]Station, error) {
	path := fmt.Sprintf("/json/stations/topvote/%d", limit)
	data, err := doGet(path)
	if err != nil {
		return nil, err
	}
	return parseStations(data)
}

// ByTag returns stations matching a tag (genre).
func ByTag(tag string, limit int) ([]Station, error) {
	path := fmt.Sprintf("/json/stations/bytag/%s?limit=%d&order=votes&reverse=true",
		url.PathEscape(tag), limit)
	data, err := doGet(path)
	if err != nil {
		return nil, err
	}
	return parseStations(data)
}

// ByCountry returns stations from a country.
func ByCountry(country string, limit int) ([]Station, error) {
	path := fmt.Sprintf("/json/stations/bycountry/%s?limit=%d&order=votes&reverse=true",
		url.PathEscape(country), limit)
	data, err := doGet(path)
	if err != nil {
		return nil, err
	}
	return parseStations(data)
}
