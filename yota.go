package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
)

const (
	yotaAPI = "https://events.ham-yota.com/api/stations"

	uploadPath = "/adif/upload"
	onAirPath  = "/on-air"
)

// yotaBaseURL is the API root of one YOTA station; the upload and on-air endpoints hang off it.
func yotaBaseURL(station string) string { return yotaAPI + "/" + station }

// uploadADIF posts an ADIF document to YOTA as the multipart file field "file".
func (y api) uploadADIF(ctx context.Context, adif, filename string) error {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	part, err := form.CreateFormFile("file", filename)
	if err == nil {
		_, err = io.WriteString(part, adif)
	}
	if err == nil {
		err = form.Close()
	}
	if err != nil {
		return fmt.Errorf("packing the ADIF for upload: %w", err)
	}
	_, _, err = y.call(ctx, http.MethodPost, uploadPath, &buf, form.FormDataContentType())
	return err
}

// onAir is what YOTA shows about a station that is on air: where and in which mode.
type onAir struct {
	Frequency string `json:"frequency"` // MHz
	Mode      string `json:"mode"`
}

// setOnAir publishes state as the station being on air.
func (y api) setOnAir(ctx context.Context, state onAir) error {
	body, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encoding the on-air state: %w", err)
	}
	_, _, err = y.call(ctx, http.MethodPost, onAirPath, bytes.NewReader(body), "application/json")
	return err
}

// clearOnAir withdraws the on-air state. A 404 means there was none to withdraw.
func (y api) clearOnAir(ctx context.Context) error {
	status, _, err := y.call(ctx, http.MethodDelete, onAirPath, nil, "")
	if err != nil && status != http.StatusNotFound {
		return err
	}
	return nil
}
