package main

import (
	"regexp"
	"strconv"
)

// qsoLine is the layout of a listed QSO; the header uses the same layout.
const qsoLine = "%-10s %-6s  %-10s %-10s %-10s  %-4s %-8s %-9s %s"

var adifTag = regexp.MustCompile(`<([A-Z0-9_]+)(?::(\d+))?(?::[A-Z])?>`)

// listQSOs prints one line per QSO in an ADIF document.
func listQSOs(report func(string, ...any), doc string) {
	for _, rec := range adifRecords(doc) {
		mode := rec["MODE"]
		if rec["SUBMODE"] != "" {
			mode += "/" + rec["SUBMODE"]
		}
		report(qsoLine, dashed(rec["QSO_DATE"]), rec["TIME_ON"], rec["STATION_CALLSIGN"], rec["CALL"], rec["OPERATOR"], rec["BAND"], mode, rec["FREQ"], rec["GRIDSQUARE"])
	}
}

// dashed turns Wavelog's YYYYMMDD into YYYY-MM-DD.
func dashed(date string) string {
	if len(date) != 8 {
		return date
	}
	return date[:4] + "-" + date[4:6] + "-" + date[6:]
}

// adifRecords splits an ADIF document into its records, each a map of field name to
// value. Wavelog writes one `<FIELD:length>value` per line, ends every record with
// `<EOR>` and the header with `<EOH>`; a length counts characters, not bytes.
func adifRecords(doc string) []map[string]string {
	var records []map[string]string
	rec := map[string]string{}
	rest := doc
	for {
		m := adifTag.FindStringSubmatchIndex(rest)
		if m == nil {
			return records
		}
		switch name, valueStart := rest[m[2]:m[3]], m[1]; name {
		case "EOR":
			records = append(records, rec)
			rec = map[string]string{}
			rest = rest[valueStart:]
		case "EOH":
			rec = map[string]string{} // the header's fields belong to no QSO
			rest = rest[valueStart:]
		default:
			n, _ := strconv.Atoi(rest[m[4]:m[5]])
			value := adifValue(rest, valueStart, n)
			rec[name] = value
			rest = rest[valueStart+len(value):]
		}
	}
}

// adifValue returns the n characters that follow pos. ADIF lengths count characters,
// not bytes, so an umlaut in a name or city must not shift the following fields.
func adifValue(doc string, pos, n int) string {
	end := min(pos+n*4, len(doc)) // no UTF-8 character is longer than 4 bytes
	chars := []rune(doc[pos:end])
	return string(chars[:min(n, len(chars))])
}
