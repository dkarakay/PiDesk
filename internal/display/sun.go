package display

import (
	"math"
	"time"
)

// SunTimes returns today's sunrise and sunset (in loc's calendar day) using
// the NOAA solar position approximation, accurate to about a minute; good
// enough for "dim at sunset". ok is false during polar day/night.
func SunTimes(day time.Time, lat, lon float64, loc *time.Location) (rise, set time.Time, ok bool) {
	d := day.In(loc)
	y, m, dd := d.Date()
	noonUTC := time.Date(y, m, dd, 12, 0, 0, 0, time.UTC)

	// Days since J2000.0 at noon UTC, corrected for longitude.
	n := float64(noonUTC.Sub(time.Date(2000, 1, 1, 12, 0, 0, 0, time.UTC)).Hours()) / 24
	jStar := n - lon/360
	mAnom := math.Mod(357.5291+0.98560028*jStar, 360)
	mr := rad(mAnom)
	c := 1.9148*math.Sin(mr) + 0.0200*math.Sin(2*mr) + 0.0003*math.Sin(3*mr)
	lambda := math.Mod(mAnom+c+180+102.9372, 360)
	jTransit := 2451545.0 + jStar + 0.0053*math.Sin(mr) - 0.0069*math.Sin(2*rad(lambda))
	sinDec := math.Sin(rad(lambda)) * math.Sin(rad(23.4397))
	cosDec := math.Cos(math.Asin(sinDec))
	cosH := (math.Sin(rad(-0.833)) - math.Sin(rad(lat))*sinDec) / (math.Cos(rad(lat)) * cosDec)
	if cosH < -1 || cosH > 1 {
		return time.Time{}, time.Time{}, false
	}
	h := deg(math.Acos(cosH))
	jRise := jTransit - h/360
	jSet := jTransit + h/360
	return julianToTime(jRise).In(loc), julianToTime(jSet).In(loc), true
}

func rad(d float64) float64 { return d * math.Pi / 180 }
func deg(r float64) float64 { return r * 180 / math.Pi }

func julianToTime(j float64) time.Time {
	unix := (j - 2440587.5) * 86400
	sec := math.Floor(unix)
	return time.Unix(int64(sec), int64((unix-sec)*1e9)).UTC()
}
