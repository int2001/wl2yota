package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

const (
	qsoPath   = "/index.php/api/v2/qso"
	radioList = "/index.php/api/v2/radio"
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
	if err := w.getJSON(ctx, qsoPath, query, &out); err != nil {
		return adifPage{}, fmt.Errorf("fetching the Wavelog QSOs newer than id %d: %w", sinceID, err)
	}
	out.Data.HasMore = out.Meta.HasMore
	return out.Data, nil
}

// newestQSO returns the most recently logged QSO, narrowed to stationID when given,
// or a zero QSO when the log holds none.
func (w api) newestQSO(ctx context.Context, stationID string) (qso, error) {
	query := url.Values{"limit": {"1"}}
	if stationID != "" {
		query.Set("station_id", stationID)
	}
	var out struct{ Data []qso }
	if err := w.getJSON(ctx, qsoPath, query, &out); err != nil {
		return qso{}, fmt.Errorf("fetching the newest QSO from Wavelog: %w", err)
	}
	if len(out.Data) == 0 {
		return qso{}, nil
	}
	return out.Data[0], nil
}

// radio is one rig Wavelog holds the CAT state of: its name, TX frequency in Hz,
// mode and when that state was last reported, in UTC. What Wavelog does not know is empty.
type radio struct {
	Radio     string `json:"radio"`
	Frequency hz     `json:"frequency"`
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

// hz is a frequency in Hz. Wavelog documents it as a number, but at least the QSO
// endpoint sends it as text, so both are read.
type hz int64

// UnmarshalJSON reads a number or numeric text; anything else is an error.
func (f *hz) UnmarshalJSON(data []byte) error {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	switch v := value.(type) {
	case float64:
		*f = hz(v)
	case nil:
		*f = 0
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return fmt.Errorf("frequency %q is not a whole number of Hz", v)
		}
		*f = hz(n)
	default:
		return fmt.Errorf("frequency %s is neither a number nor numeric text", data)
	}
	return nil
}

// qso is what the on-air state needs to know about the newest logged contact.
type qso struct {
	Call      string `json:"call"`
	Frequency hz     `json:"freq"` // TX frequency in Hz
	Mode      string `json:"mode"`
	Submode   string `json:"submode"`
	StartedAt string `json:"qso_date"`     // UTC
	EndedAt   string `json:"qso_date_off"` // UTC
}

// lastHeard is when the QSO ended, or started when no end is known; zero when neither reads.
// A long ragchew that began a while ago is still a station that is on air.
func (q qso) lastHeard() time.Time {
	var latest time.Time
	for _, stamp := range []string{q.StartedAt, q.EndedAt} {
		if at, err := time.ParseInLocation(time.DateTime, stamp, time.UTC); err == nil && at.After(latest) {
			latest = at
		}
	}
	return latest
}

// mode is the QSO's mode, or its submode when Wavelog filed it only there.
func (q qso) mode() string {
	if q.Mode != "" {
		return q.Mode
	}
	return q.Submode
}
