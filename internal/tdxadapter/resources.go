package tdxadapter

import (
	"context"
	"fmt"
	"slices"
)

// CityEntry is a city with the aliases ResolveCity accepts.
type CityEntry struct {
	City
	Aliases []string `json:"aliases,omitempty"`
}

// CityEntries lists the cities for the tdx://locations/cities resource.
func CityEntries() []CityEntry {
	out := make([]CityEntry, len(cities))
	for i, c := range cities {
		out[i] = CityEntry{City: c.City, Aliases: slices.Clone(c.aliases)}
	}
	return out
}

// MetroSystemEntry is a metro system with its aliases and the endpoints
// that support it.
type MetroSystemEntry struct {
	MetroSystem
	Aliases   []string `json:"aliases,omitempty"`
	LiveBoard bool     `json:"live_board"`
}

// MetroSystemEntries lists the metro systems for tdx://rail/systems.
func MetroSystemEntries() []MetroSystemEntry {
	out := make([]MetroSystemEntry, len(metroSystems))
	for i, s := range metroSystems {
		out[i] = MetroSystemEntry{MetroSystem: s.MetroSystem, Aliases: slices.Clone(s.aliases),
			LiveBoard: slices.Contains(metroEndpoint("LiveBoard"), s.Code)}
	}
	return out
}

// RailStationList is the output of the rail station resources.
type RailStationList struct {
	RetrievedAt string        `json:"retrieved_at"`
	System      string        `json:"system"`
	Count       int           `json:"count"`
	Stations    []RailStation `json:"stations"`
}

// RailStations lists every station of tra or thsr (cached 24 hours).
func (c *Client) RailStations(ctx context.Context, system string) (RailStationList, error) {
	ctx, cancel, err := c.startCall(ctx)
	defer cancel()
	if err != nil {
		return RailStationList{}, err
	}
	if system != systemTRA && system != systemTHSR {
		return RailStationList{}, fmt.Errorf("system 必須是 %s 或 %s", systemTRA, systemTHSR)
	}
	t := railTarget{System: system}
	stations, err := c.railStations(ctx, t)
	if err != nil {
		return RailStationList{}, err
	}
	out := RailStationList{RetrievedAt: c.retrievedAt(), System: system, Stations: make([]RailStation, 0, len(stations))}
	for _, s := range stations {
		out.Stations = append(out.Stations, toRailStation(s, t))
	}
	out.Count = len(out.Stations)
	return out, nil
}
