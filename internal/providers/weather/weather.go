// Package weather fetches current conditions and a short forecast from
// Open-Meteo (https://open-meteo.com — free, no API key).
package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

type Provider struct {
	Lat, Lon float64
	Timezone string
	Imperial bool
	Every    time.Duration
	Client   *http.Client
	BaseURL  string // overridable in tests
}

func (p *Provider) ID() string              { return "weather" }
func (p *Provider) Interval() time.Duration { return p.Every }

// CacheKey: a different place or unit system invalidates the cached forecast.
func (p *Provider) CacheKey() string {
	// "v2": bump when the Weather payload gains fields (v2 added hours + uv).
	return fmt.Sprintf("v2|%.4f,%.4f,%s,%v", p.Lat, p.Lon, p.Timezone, p.Imperial)
}

// Weather is the payload sent to the screen.
type Weather struct {
	TempUnit  string `json:"tempUnit"` // "°F" or "°C"
	WindUnit  string `json:"windUnit"` // "mph" or "km/h"
	Current   Now    `json:"current"`
	Days      []Day  `json:"days"`    // today first
	Hours     []Hour `json:"hours"`   // from the current hour, next 24
	Sunrise   int64  `json:"sunrise"` // unix seconds, today
	Sunset    int64  `json:"sunset"`
	UpdatedAt int64  `json:"updatedAt"` // Open-Meteo's observation time
}

type Now struct {
	Temp      float64 `json:"temp"`
	FeelsLike float64 `json:"feelsLike"`
	Wind      float64 `json:"wind"`
	Humidity  float64 `json:"humidity"`
	Code      int     `json:"code"`
	IsDay     bool    `json:"isDay"`
	Text      string  `json:"text"`
	Icon      string  `json:"icon"`
}

type Hour struct {
	Time       int64   `json:"time"` // unix seconds
	Temp       float64 `json:"temp"`
	PrecipProb int     `json:"precipProb"`
	Icon       string  `json:"icon"`
}

type Day struct {
	Date       string  `json:"date"` // YYYY-MM-DD, local
	High       float64 `json:"high"`
	Low        float64 `json:"low"`
	PrecipProb int     `json:"precipProb"`
	UV         float64 `json:"uv"`
	Code       int     `json:"code"`
	Text       string  `json:"text"`
	Icon       string  `json:"icon"`
}

// apiResponse mirrors the subset of Open-Meteo's JSON we request.
type apiResponse struct {
	Current struct {
		Time        int64   `json:"time"`
		Temp        float64 `json:"temperature_2m"`
		Apparent    float64 `json:"apparent_temperature"`
		Humidity    float64 `json:"relative_humidity_2m"`
		WindSpeed   float64 `json:"wind_speed_10m"`
		WeatherCode int     `json:"weather_code"`
		IsDay       int     `json:"is_day"`
	} `json:"current"`
	Daily struct {
		Time        []int64    `json:"time"`
		WeatherCode []int      `json:"weather_code"`
		Max         []float64  `json:"temperature_2m_max"`
		Min         []float64  `json:"temperature_2m_min"`
		PrecipProb  []*int     `json:"precipitation_probability_max"`
		UV          []*float64 `json:"uv_index_max"`
		Sunrise     []int64    `json:"sunrise"`
		Sunset      []int64    `json:"sunset"`
	} `json:"daily"`
	Hourly struct {
		Time        []int64   `json:"time"`
		Temp        []float64 `json:"temperature_2m"`
		PrecipProb  []*int    `json:"precipitation_probability"`
		WeatherCode []int     `json:"weather_code"`
		IsDay       []int     `json:"is_day"`
	} `json:"hourly"`
	UTCOffsetSeconds int `json:"utc_offset_seconds"`
}

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	base := p.BaseURL
	if base == "" {
		base = "https://api.open-meteo.com/v1/forecast"
	}
	q := url.Values{
		"latitude":      {strconv.FormatFloat(p.Lat, 'f', 4, 64)},
		"longitude":     {strconv.FormatFloat(p.Lon, 'f', 4, 64)},
		"timezone":      {p.Timezone},
		"timeformat":    {"unixtime"},
		"forecast_days": {"7"},
		"current":       {"temperature_2m,apparent_temperature,relative_humidity_2m,wind_speed_10m,weather_code,is_day"},
		"daily":         {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,uv_index_max,sunrise,sunset"},
		"hourly":        {"temperature_2m,precipitation_probability,weather_code,is_day"},
	}
	if p.Imperial {
		q.Set("temperature_unit", "fahrenheit")
		q.Set("wind_speed_unit", "mph")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PiDesk/0.1")
	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("open-meteo: HTTP %d", res.StatusCode)
	}
	var r apiResponse
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return nil, fmt.Errorf("open-meteo: %w", err)
	}
	return p.convert(r)
}

func (p *Provider) convert(r apiResponse) (*Weather, error) {
	d := r.Daily
	n := len(d.Time)
	if n == 0 || len(d.Max) != n || len(d.Min) != n || len(d.WeatherCode) != n || len(d.Sunrise) != n || len(d.Sunset) != n {
		return nil, fmt.Errorf("open-meteo: malformed daily block")
	}
	w := &Weather{
		TempUnit: "°C", WindUnit: "km/h",
		Sunrise: d.Sunrise[0], Sunset: d.Sunset[0], UpdatedAt: r.Current.Time,
	}
	if p.Imperial {
		w.TempUnit, w.WindUnit = "°F", "mph"
	}
	c := r.Current
	text, icon := Describe(c.WeatherCode, c.IsDay == 1)
	w.Current = Now{
		Temp: c.Temp, FeelsLike: c.Apparent, Wind: c.WindSpeed, Humidity: c.Humidity,
		Code: c.WeatherCode, IsDay: c.IsDay == 1, Text: text, Icon: icon,
	}
	offset := time.Duration(r.UTCOffsetSeconds) * time.Second
	for i := range n {
		text, icon := Describe(d.WeatherCode[i], true)
		day := Day{
			Date: time.Unix(d.Time[i], 0).UTC().Add(offset).Format("2006-01-02"),
			High: d.Max[i], Low: d.Min[i], Code: d.WeatherCode[i], Text: text, Icon: icon,
		}
		if i < len(d.PrecipProb) && d.PrecipProb[i] != nil {
			day.PrecipProb = *d.PrecipProb[i]
		}
		if i < len(d.UV) && d.UV[i] != nil {
			day.UV = *d.UV[i]
		}
		w.Days = append(w.Days, day)
	}

	// Hourly: from the hour containing "now" (Open-Meteo's current time), 24 entries.
	hr := r.Hourly
	nh := min(len(hr.Time), len(hr.Temp), len(hr.WeatherCode), len(hr.IsDay))
	for i := 0; i < nh && len(w.Hours) < 24; i++ {
		if hr.Time[i]+3600 <= r.Current.Time {
			continue // already past
		}
		_, icon := Describe(hr.WeatherCode[i], hr.IsDay[i] == 1)
		h := Hour{Time: hr.Time[i], Temp: hr.Temp[i], Icon: icon}
		if i < len(hr.PrecipProb) && hr.PrecipProb[i] != nil {
			h.PrecipProb = *hr.PrecipProb[i]
		}
		w.Hours = append(w.Hours, h)
	}
	return w, nil
}

// Describe maps a WMO weather code to a short label and an icon name.
func Describe(code int, isDay bool) (text, icon string) {
	clear, partly := "clear-day", "partly-day"
	if !isDay {
		clear, partly = "clear-night", "partly-night"
	}
	switch code {
	case 0:
		return "Clear", clear
	case 1:
		return "Mostly clear", clear
	case 2:
		return "Partly cloudy", partly
	case 3:
		return "Overcast", "cloudy"
	case 45, 48:
		return "Fog", "fog"
	case 51, 53, 55:
		return "Drizzle", "rain"
	case 56, 57:
		return "Freezing drizzle", "sleet"
	case 61:
		return "Light rain", "rain"
	case 63:
		return "Rain", "rain"
	case 65:
		return "Heavy rain", "rain"
	case 66, 67:
		return "Freezing rain", "sleet"
	case 71:
		return "Light snow", "snow"
	case 73:
		return "Snow", "snow"
	case 75, 77:
		return "Heavy snow", "snow"
	case 80, 81:
		return "Showers", "rain"
	case 82:
		return "Heavy showers", "rain"
	case 85, 86:
		return "Snow showers", "snow"
	case 95:
		return "Thunderstorm", "thunder"
	case 96, 99:
		return "Thunderstorm, hail", "thunder"
	}
	return "Unknown", "cloudy"
}
