package web_test

import (
	"strings"
	"testing"
)

// NASA asks for a credit wherever FIRMS data is used. The CAMS forecast covers PM10 and dust as well as pollen.
func TestSourcePagesCreditFIRMSAndAirForecast(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, wants := range map[string][]string{
		"/":                  {"Пожари от NASA FIRMS", "Прогнози на CAMS за прашец и ФПЧ10"},
		"/en/":               {"NASA FIRMS fires", "CAMS pollen and PM10 forecasts"},
		"/about-the-data":    {"Използваме данни от системата FIRMS на NASA", "Прогнози за прашец, ФПЧ10 и прах от Сахара от CAMS"},
		"/en/about-the-data": {"Fire Information for Resource Management System (FIRMS)", "Pollen, PM10 and Saharan dust forecasts from CAMS"},
		"/terms":             {"<li>топлинни сигнали от спътник от системата FIRMS на NASA</li>", "OpenStreetMap, NASA, НИМХ", "условията на NASA LANCE", "прогнозите за прашец, ФПЧ10 и прах от Сахара от CAMS"},
		"/en/terms":          {"<li>satellite heat detections from NASA&#39;s FIRMS system</li>", "OpenStreetMap, NASA, NIMH", "subject to the NASA LANCE terms", "the CAMS pollen, PM10 and Saharan dust forecasts"},
		"/licences":          {"Прогнози за прашец, ФПЧ10 и прах от Сахара (европейски ансамбъл на CAMS), обобщени по райони от Канарче"},
		"/en/licences":       {"Pollen, PM10 and Saharan dust forecasts (CAMS European ensemble), aggregated per area by Kanarche"},
		"/open-data":         {"условията на NASA LANCE", "прогнозите за прашец, ФПЧ10 и прах от Сахара"},
		"/en/open-data":      {"subject to the NASA LANCE terms", "pollen, PM10 and Saharan dust forecasts"},
	} {
		body := fetch(t, rr, path).Body.String()
		for _, w := range wants {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %q", path, w)
			}
		}
	}
	for _, path := range []string{"/", "/en/"} {
		if !strings.Contains(footerOf(t, fetch(t, rr, path).Body.String()), `href="https://www.earthdata.nasa.gov/data/tools/firms"`) {
			t.Errorf("%s footer has no FIRMS link", path)
		}
	}
}
