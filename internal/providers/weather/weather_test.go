package weather

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sample = `{
 "utc_offset_seconds": -25200,
 "current": {"time": 1765353600, "temperature_2m": 54.3, "apparent_temperature": 51.0,
   "relative_humidity_2m": 40, "wind_speed_10m": 5.2, "weather_code": 2, "is_day": 0},
 "daily": {
   "time": [1765350000, 1765436400],
   "weather_code": [2, 61],
   "temperature_2m_max": [70.1, 72.4],
   "temperature_2m_min": [43.0, 45.2],
   "precipitation_probability_max": [5, null],
   "sunrise": [1765375920, 1765462380],
   "sunset": [1765412700, 1765499100],
   "uv_index_max": [4.5, null]
 },
 "hourly": {
   "time": [1765350000, 1765353600, 1765357200],
   "temperature_2m": [44.0, 43.0, 41.5],
   "precipitation_probability": [0, 10, null],
   "weather_code": [0, 2, 3],
   "is_day": [0, 0, 0]
 }}`

func TestFetchImperial(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.RawQuery
		w.Write([]byte(sample))
	}))
	defer srv.Close()

	p := &Provider{Lat: 32.2226, Lon: -110.9747, Timezone: "America/Phoenix", Imperial: true, Every: time.Hour, BaseURL: srv.URL}
	v, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	w := v.(*Weather)

	for _, want := range []string{"temperature_unit=fahrenheit", "wind_speed_unit=mph", "timeformat=unixtime"} {
		if !strings.Contains(got, want) {
			t.Errorf("query %q missing %q", got, want)
		}
	}
	if w.TempUnit != "°F" || w.WindUnit != "mph" {
		t.Errorf("units = %s %s", w.TempUnit, w.WindUnit)
	}
	if w.Current.Text != "Partly cloudy" || w.Current.Icon != "partly-night" {
		t.Errorf("current = %q %q", w.Current.Text, w.Current.Icon)
	}
	if len(w.Days) != 2 || w.Days[0].Date != "2025-12-10" || w.Days[1].Icon != "rain" {
		t.Errorf("days = %+v", w.Days)
	}
	// current time 1765353600: the 1765350000 hour is over, so hours start at the current hour
	if len(w.Hours) != 2 || w.Hours[0].Temp != 43.0 || w.Hours[0].PrecipProb != 10 || w.Hours[1].Icon != "cloudy" {
		t.Errorf("hours = %+v", w.Hours)
	}
	if w.Days[0].UV != 4.5 || w.Days[1].UV != 0 {
		t.Errorf("uv = %v %v", w.Days[0].UV, w.Days[1].UV)
	}
	if w.Days[0].PrecipProb != 5 || w.Days[1].PrecipProb != 0 {
		t.Errorf("precip = %d %d", w.Days[0].PrecipProb, w.Days[1].PrecipProb)
	}
}

func TestFetchHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	p := &Provider{Every: time.Hour, BaseURL: srv.URL}
	if _, err := p.Fetch(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}
