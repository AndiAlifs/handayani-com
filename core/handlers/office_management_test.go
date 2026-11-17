package handlers

import (
	"testing"

	"handayani-core/models"
)

// ClockIn reads these fields directly, so an office saved with any of them
// wrong breaks attendance quietly: nobody inside a 0 m radius, no lateness
// from an unparsable time.
func TestValidateOffice(t *testing.T) {
	ok := models.OfficeLocation{
		Name: "Kantor Kendari", Latitude: -3.987, Longitude: 122.501,
		AllowedRadiusMeters: 100, ClockInTime: "08:00",
	}
	if msg := validateOffice(ok); msg != "" {
		t.Fatalf("a valid office was rejected: %s", msg)
	}

	bad := map[string]func(o *models.OfficeLocation){
		"blank name":        func(o *models.OfficeLocation) { o.Name = "   " },
		"zero radius":       func(o *models.OfficeLocation) { o.AllowedRadiusMeters = 0 },
		"negative radius":   func(o *models.OfficeLocation) { o.AllowedRadiusMeters = -5 },
		"latitude > 90":     func(o *models.OfficeLocation) { o.Latitude = 91 },
		"longitude < -180":  func(o *models.OfficeLocation) { o.Longitude = -181 },
		"time not HH:MM":    func(o *models.OfficeLocation) { o.ClockInTime = "8 pagi" },
		"time out of range": func(o *models.OfficeLocation) { o.ClockInTime = "25:00" },
	}
	for name, mutate := range bad {
		o := ok
		mutate(&o)
		if msg := validateOffice(o); msg == "" {
			t.Errorf("%s was accepted", name)
		}
	}

	// No clock-in time is allowed: lateness simply is not computed.
	o := ok
	o.ClockInTime = ""
	if msg := validateOffice(o); msg != "" {
		t.Errorf("an office without a clock-in time was rejected: %s", msg)
	}
}
