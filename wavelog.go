package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

const (
	adifExport = "/index.php/api/v2/qso"
	radioList  = "/index.php/api/v2/radio"
)

// adifPage is one page of Wavelog's ADIF export: the QSOs above the requested id, ordered by id.
type adifPage struct {
	Exported      int    `json:"exported"`      // QSOs in ADIF
	LastFetchedID int64  `json:"lastfetchedid"` // highest QSO id in ADIF, the id to continue from
	ADIF          string `json:"adif"`          // the document, empty when nothing was exported
	HasMore       bool   `json:"-"`             // copied from meta.has_more by fetchADIF
}

// fetchADIF exports up to 5000 QSOs with an id above sinceID. stationID (comma-separated
// location ids) and qsoSince (YYYY-MM-DD) are optional filters that Wavelog applies itself.
func (w api) fetchADIF(ctx context.Context, sinceID int64, stationID, qsoSince string) (adifPage, error) {
	query := url.Values{"format": {"adif"}, "per_page": {"5000"}, "since_id": {strconv.FormatInt(sinceID, 10)}}
	if stationID != "" {
		query.Set("station_id", stationID)
	}
	if qsoSince != "" {
		query.Set("qso_since", qsoSince)
	}
	var out struct {
		Data adifPage
		Meta struct {
			HasMore bool `json:"has_more"`
		}
	}
	if err := w.getJSON(ctx, adifExport, query, &out); err != nil {
		return adifPage{}, fmt.Errorf("fetching the Wavelog QSOs newer than id %d: %w", sinceID, err)
	}
	out.Data.HasMore = out.Meta.HasMore
	return out.Data, nil
}

// radio is one rig Wavelog holds the CAT state of: its name, TX frequency in Hz,
// mode and when that state was last reported, in UTC. What Wavelog does not know is empty.
type radio struct {
	Radio     string `json:"radio"`
	Frequency int64  `json:"frequency"`
	Mode      string `json:"mode"`
	UpdatedAt string `json:"updated_at"`
}

// radios lists every CAT radio the token may see, each with its last reported state.
func (w api) radios(ctx context.Context) ([]radio, error) {
	var out struct{ Data []radio }
	if err := w.getJSON(ctx, radioList, nil, &out); err != nil {
		return nil, fmt.Errorf("fetching the radio states from Wavelog: %w", err)
	}
	return out.Data, nil
}
