package web_test

import (
	"html"
	"strings"
	"testing"
)

func TestLicencesCreditsFIRMS(t *testing.T) {
	rr := renderer(t, fixture(t))
	const link = `<a href="https://www.earthdata.nasa.gov/data/tools/firms" rel="noopener noreferrer">NASA FIRMS</a></strong>: `
	const terms = ` <a href="https://www.earthdata.nasa.gov/data/projects/lance/disclaimer" rel="noopener noreferrer">`
	for path, want := range map[string]string{
		"/licences": link + `Топлинни сигнали от спътниците NOAA-20 и NOAA-21 (VIIRS 375 m). ` +
			`Използваме данни от системата FIRMS на NASA (Fire Information for Resource Management System), част от ESDIS на NASA.` +
			terms + `Условия и отказ от отговорност на NASA LANCE</a>.</li>`,
		"/en/licences": link + `Heat detections from the NOAA-20 and NOAA-21 satellites (VIIRS 375 m). ` +
			`We acknowledge the use of data from NASA's Fire Information for Resource Management System (FIRMS), part of NASA's ESDIS.` +
			terms + `NASA LANCE disclaimer</a>.</li>`,
	} {
		if body := html.UnescapeString(fetch(t, rr, path).Body.String()); !strings.Contains(body, want) {
			t.Errorf("%s lacks the FIRMS entry", path)
		}
	}
}
