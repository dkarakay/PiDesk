package calendar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Shaped like Google Calendar's export: CRLF lines, TZID times, a weekly
// recurring event with one deleted and one moved occurrence, an all-day
// multi-day event, a cancelled event and an event outside the window.
const googleICS = "BEGIN:VCALENDAR\r\n" +
	"PRODID:-//Google Inc//Google Calendar 70.9054//EN\r\n" +
	"VERSION:2.0\r\n" +
	"X-WR-TIMEZONE:America/Phoenix\r\n" +
	"BEGIN:VEVENT\r\n" +
	"DTSTART;TZID=America/Phoenix:20261201T090000\r\n" +
	"DTEND;TZID=America/Phoenix:20261201T100000\r\n" +
	"RRULE:FREQ=WEEKLY;BYDAY=TU\r\n" +
	"EXDATE;TZID=America/Phoenix:20261215T090000\r\n" +
	"UID:weekly@google.com\r\n" +
	"SUMMARY:Group meeting\r\n" +
	"LOCATION:Room 201\\, Gould-Simpson\r\n" +
	"END:VEVENT\r\n" +
	"BEGIN:VEVENT\r\n" +
	"DTSTART;TZID=America/Phoenix:20261222T110000\r\n" +
	"DTEND;TZID=America/Phoenix:20261222T120000\r\n" +
	"RECURRENCE-ID;TZID=America/Phoenix:20261222T090000\r\n" +
	"UID:weekly@google.com\r\n" +
	"SUMMARY:Group meeting (moved)\r\n" +
	"END:VEVENT\r\n" +
	"BEGIN:VEVENT\r\n" +
	"DTSTART;VALUE=DATE:20261210\r\n" +
	"DTEND;VALUE=DATE:20261212\r\n" +
	"UID:trip@google.com\r\n" +
	"SUMMARY:Conference trip\r\n" +
	"END:VEVENT\r\n" +
	"BEGIN:VEVENT\r\n" +
	"DTSTART;VALUE=DATE:20261225\r\n" +
	"DTEND;VALUE=DATE:20261226\r\n" +
	"UID:xmas@google.com\r\n" +
	"SUMMARY:Christmas\r\n" +
	"END:VEVENT\r\n" +
	"BEGIN:VEVENT\r\n" +
	"DTSTART:20261209T200000Z\r\n" +
	"DTEND:20261209T210000Z\r\n" +
	"UID:cancel@google.com\r\n" +
	"STATUS:CANCELLED\r\n" +
	"SUMMARY:Cancelled call\r\n" +
	"END:VEVENT\r\n" +
	"BEGIN:VEVENT\r\n" +
	"DTSTART:20270301T200000Z\r\n" +
	"DTEND:20270301T210000Z\r\n" +
	"UID:far@google.com\r\n" +
	"SUMMARY:Far future\r\n" +
	"END:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

func TestFetchGoogleStyle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		w.Write([]byte(googleICS))
	}))
	defer srv.Close()

	phx, _ := time.LoadLocation("America/Phoenix")
	p := &Provider{
		Sources:   []Source{{Name: "Personal", URL: srv.URL + "/private-secret/basic.ics", Color: "#e0a040"}},
		Location:  phx,
		DaysAhead: 21,
		Every:     time.Minute,
		Now:       func() time.Time { return time.Date(2026, 12, 9, 8, 0, 0, 0, phx) },
	}
	v, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := v.(*Agenda)

	var got []string
	for _, e := range a.Events {
		got = append(got, e.Day+" "+e.Title)
	}
	want := []string{
		"2026-12-10 Conference trip",
		"2026-12-22 Group meeting (moved)",
		"2026-12-25 Christmas",
		"2026-12-29 Group meeting",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("events:\n got %q\nwant %q", got, want)
	}

	trip := a.Events[0]
	if !trip.AllDay || trip.EndDay != "2026-12-11" {
		t.Errorf("trip: allDay=%v endDay=%s, want true 2026-12-11", trip.AllDay, trip.EndDay)
	}
	if xmas := a.Events[2]; !xmas.AllDay || xmas.EndDay != "2026-12-25" {
		t.Errorf("one-day all-day event: %+v", xmas)
	}
	if a.Events[3].Location != "Room 201, Gould-Simpson" {
		t.Errorf("location = %q", a.Events[3].Location)
	}
	moved := a.Events[1]
	if got := time.Unix(moved.Start, 0).In(phx).Format("15:04"); got != "11:00" {
		t.Errorf("moved occurrence starts %s, want 11:00", got)
	}
	if a.Events[0].Color != "#e0a040" || a.Events[0].Calendar != "Personal" {
		t.Errorf("calendar/color not carried: %+v", a.Events[0])
	}
}

func TestErrorsNeverContainTheSecretURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()
	secret := srv.URL + "/calendar/ical/me%40gmail.com/private-abc123/basic.ics"
	p := &Provider{Sources: []Source{{Name: "Personal", URL: secret}}, DaysAhead: 7, Every: time.Minute}
	_, err := p.Fetch(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "private-abc123") {
		t.Fatalf("error leaks the secret URL: %v", err)
	}

	// Network failure (connection refused) must not leak it either.
	srv.Close()
	_, err = p.Fetch(context.Background())
	if err == nil || strings.Contains(err.Error(), "private-abc123") {
		t.Fatalf("bad network error: %v", err)
	}
}

func TestOneFailingCalendarKeepsTheOthers(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(googleICS)) }))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer bad.Close()

	phx, _ := time.LoadLocation("America/Phoenix")
	p := &Provider{
		Sources:  []Source{{Name: "Work", URL: bad.URL}, {Name: "Personal", URL: ok.URL}},
		Location: phx, DaysAhead: 21, Every: time.Minute,
		Now: func() time.Time { return time.Date(2026, 12, 9, 8, 0, 0, 0, phx) },
	}
	v, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := v.(*Agenda)
	if len(a.Events) != 4 || len(a.Failed) != 1 || a.Failed[0] != "Work" {
		t.Fatalf("events=%d failed=%v", len(a.Events), a.Failed)
	}
}

// Outlook/Exchange exports use Windows zone names and sometimes display names.
func TestOutlookTimeZones(t *testing.T) {
	phx, _ := time.LoadLocation("America/Phoenix")
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:Microsoft Exchange Server 2010\r\n" +
		"BEGIN:VEVENT\r\nUID:o1\r\nDTSTAMP:20261201T000000Z\r\n" +
		"DTSTART;TZID=US Mountain Standard Time:20261210T140000\r\n" +
		"DTEND;TZID=US Mountain Standard Time:20261210T150000\r\n" +
		"SUMMARY:Lab meeting\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:o2\r\nDTSTAMP:20261201T000000Z\r\n" +
		"DTSTART;TZID=\"(UTC-07:00) Arizona\":20261211T090000\r\n" +
		"DTEND;TZID=\"(UTC-07:00) Arizona\":20261211T100000\r\n" +
		"SUMMARY:Seminar\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:o3\r\nDTSTAMP:20261201T000000Z\r\n" +
		"DTSTART;TZID=Turkey Standard Time:20261212T200000\r\n" +
		"DTEND;TZID=Turkey Standard Time:20261212T210000\r\n" +
		"SUMMARY:Call with family\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	from := time.Date(2026, 12, 9, 0, 0, 0, 0, phx)
	evs, err := Parse([]byte(ics), Source{Name: "School"}, from, from.AddDate(0, 0, 7), phx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"Lab meeting": "12-10 14:00", "Seminar": "12-11 09:00", "Call with family": "12-12 10:00"}
	if len(evs) != len(want) {
		t.Fatalf("got %d events", len(evs))
	}
	for _, e := range evs {
		got := time.Unix(e.Start, 0).In(phx).Format("01-02 15:04")
		if got != want[e.Title] {
			t.Errorf("%s starts %s (Phoenix), want %s", e.Title, got, want[e.Title])
		}
	}
}
