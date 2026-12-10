package calendar

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/apognu/gocal/parser"
)

// Outlook / Exchange calendars name time zones the Windows way
// ("US Mountain Standard Time") or by display name ("(UTC-07:00) Arizona").
// gocal falls back to UTC for names Go doesn't know, which would shift
// those events by hours, so we translate them first.

// Subset of the Unicode CLDR windowsZones table (territory "001").
var windowsZones = map[string]string{
	"Dateline Standard Time":          "Etc/GMT+12",
	"Hawaiian Standard Time":          "Pacific/Honolulu",
	"Alaskan Standard Time":           "America/Anchorage",
	"Pacific Standard Time":           "America/Los_Angeles",
	"Pacific Standard Time (Mexico)":  "America/Tijuana",
	"US Mountain Standard Time":       "America/Phoenix",
	"Mountain Standard Time":          "America/Denver",
	"Mountain Standard Time (Mexico)": "America/Mazatlan",
	"Central Standard Time":           "America/Chicago",
	"Central Standard Time (Mexico)":  "America/Mexico_City",
	"Eastern Standard Time":           "America/New_York",
	"US Eastern Standard Time":        "America/Indianapolis",
	"Atlantic Standard Time":          "America/Halifax",
	"SA Pacific Standard Time":        "America/Bogota",
	"E. South America Standard Time":  "America/Sao_Paulo",
	"UTC":                             "Etc/UTC",
	"Coordinated Universal Time":      "Etc/UTC",
	"GMT Standard Time":               "Europe/London",
	"Greenwich Standard Time":         "Atlantic/Reykjavik",
	"W. Europe Standard Time":         "Europe/Berlin",
	"Central Europe Standard Time":    "Europe/Budapest",
	"Central European Standard Time":  "Europe/Warsaw",
	"Romance Standard Time":           "Europe/Paris",
	"GTB Standard Time":               "Europe/Bucharest",
	"E. Europe Standard Time":         "Europe/Chisinau",
	"FLE Standard Time":               "Europe/Kiev",
	"Turkey Standard Time":            "Europe/Istanbul",
	"Israel Standard Time":            "Asia/Jerusalem",
	"Russian Standard Time":           "Europe/Moscow",
	"Arabian Standard Time":           "Asia/Dubai",
	"India Standard Time":             "Asia/Calcutta",
	"China Standard Time":             "Asia/Shanghai",
	"Tokyo Standard Time":             "Asia/Tokyo",
	"Korea Standard Time":             "Asia/Seoul",
	"AUS Eastern Standard Time":       "Australia/Sydney",
	"New Zealand Standard Time":       "Pacific/Auckland",
}

// Display names Outlook sometimes uses, keyed by the text after "(UTC±hh:mm) ".
var displayZones = map[string]string{
	"Arizona":                           "America/Phoenix",
	"Mountain Time (US & Canada)":       "America/Denver",
	"Pacific Time (US & Canada)":        "America/Los_Angeles",
	"Central Time (US & Canada)":        "America/Chicago",
	"Eastern Time (US & Canada)":        "America/New_York",
	"Alaska":                            "America/Anchorage",
	"Hawaii":                            "Pacific/Honolulu",
	"Istanbul":                          "Europe/Istanbul",
	"Coordinated Universal Time":        "Etc/UTC",
	"Dublin, Edinburgh, Lisbon, London": "Europe/London",
	"Amsterdam, Berlin, Bern, Rome, Stockholm, Vienna": "Europe/Berlin",
}

var utcPrefix = regexp.MustCompile(`^\(UTC(?:([+-])(\d{2}):(\d{2}))?\)\s*(.*)$`)

// resolveTZ turns any TZID we may meet into a location, or returns an error
// so gocal can try its own fallbacks.
func resolveTZ(tzid string) (*time.Location, error) {
	id := strings.Trim(strings.TrimSpace(tzid), `"`)
	if loc, err := time.LoadLocation(id); err == nil {
		return loc, nil
	}
	if iana, ok := windowsZones[id]; ok {
		return time.LoadLocation(iana)
	}
	if m := utcPrefix.FindStringSubmatch(id); m != nil {
		if iana, ok := displayZones[m[4]]; ok {
			return time.LoadLocation(iana)
		}
		// Unknown name: at least use the stated offset (no DST rules, but
		// far better than silently using UTC).
		off := 0
		if m[1] != "" {
			h, _ := strconv.Atoi(m[2])
			mi, _ := strconv.Atoi(m[3])
			off = h*3600 + mi*60
			if m[1] == "-" {
				off = -off
			}
		}
		return time.FixedZone(id, off), nil
	}
	return parser.LoadTimezone(id)
}

func init() { parser.TZMapper = resolveTZ }
