package web_test

import (
	"html"
	"strings"
	"testing"
)

func TestLicencesCreditsMeteoAlarmWithTheDelayNote(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, want := range map[string]string{
		"/licences": `<a href="https://www.meteoalarm.org" rel="noopener noreferrer">MeteoAlarm</a></strong>: Предупреждения за времето. Лиценз: ` +
			`<a href="https://creativecommons.org/licenses/by/4.0/" rel="noopener noreferrer">CC BY 4.0</a>. ` +
			`Възможно е предупрежденията тук да се появят по-късно, отколкото на www.meteoalarm.org. Най-актуалната информация от националните метеорологични и хидроложки служби е на www.meteoalarm.org.</li>`,
		"/en/licences": `<a href="https://www.meteoalarm.org" rel="noopener noreferrer">MeteoAlarm</a></strong>: Weather warnings. Licence: ` +
			`<a href="https://creativecommons.org/licenses/by/4.0/" rel="noopener noreferrer">CC BY 4.0</a>. ` +
			`Time delays between this website and the www.meteoalarm.org website are possible. For the most up-to-date awareness information as published by the participating National Meteorological and Hydrological Services, please refer to www.meteoalarm.org.</li>`,
	} {
		if body := html.UnescapeString(fetch(t, rr, path).Body.String()); !strings.Contains(body, want) {
			t.Errorf("%s lacks the MeteoAlarm entry", path)
		}
	}
}
