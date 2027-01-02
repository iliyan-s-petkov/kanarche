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

func TestHomeMapCarriesTheWarningsLayer(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, want := range map[string][]string{
		"/": {`data-warnings-layer="true"`, `data-warnings-url="https://www.meteoalarm.org"`,
			`data-t-warnings-layer="Предупреждения за времето"`, `data-t-warnings-none="Няма предупреждения в момента"`,
			`data-t-warnings-title="Предупреждение за времето: {level} ниво"`,
			`data-t-warnings-level-yellow="жълто"`, `data-t-warnings-level-orange="оранжево"`, `data-t-warnings-level-red="червено"`,
			`data-t-warnings-time="В сила от {from} ч. до {to} ч."`,
			`data-t-warnings-source="Издадено от НИМХ на {sent} ч. Източник: {link}"`,
			`data-t-warnings-province="Област {name}"`, `data-t-warnings-province-sofiyska-oblast="Софийска област"`,
			`data-t-warnings-province-sofia-grad-oblast="Област София-град"`},
		"/en/": {`data-t-warnings-layer="Weather warnings"`, `data-t-warnings-none="No warnings right now"`,
			`data-t-warnings-title="Weather warning: {level} level"`,
			`data-t-warnings-level-yellow="yellow"`, `data-t-warnings-level-orange="orange"`, `data-t-warnings-level-red="red"`,
			`data-t-warnings-time="In force from {from} to {to}."`,
			`data-t-warnings-source="Issued by NIMH on {sent}. Source: {link}"`,
			`data-t-warnings-province="{name} Province"`},
	} {
		body := html.UnescapeString(fetch(t, rr, path).Body.String())
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %s", path, w)
			}
		}
	}
	for _, path := range []string{"/area/sofia", "/embed/area/sofia"} {
		if strings.Contains(fetch(t, rr, path).Body.String(), "data-warnings-layer") {
			t.Errorf("%s: the warnings layer is for the home map only", path)
		}
	}
}

func TestAreaPageHoldsAHiddenWarningsBoxForItsProvince(t *testing.T) {
	rr := renderer(t, fixture(t))
	body := html.UnescapeString(fetch(t, rr, "/en/area/sofia").Body.String())
	at := strings.Index(body, `<div class="weather-warnings"`)
	if at < 0 {
		t.Fatal("no warnings box")
	}
	tag := body[at : at+strings.Index(body[at:], "</div>")]
	for _, w := range []string{`data-island="weatherwarnings"`, `data-province="sofia"`, `data-t-warnings-title="Weather warning: {level} level"`, " hidden>"} {
		if !strings.Contains(tag, w) {
			t.Errorf("box lacks %s", w)
		}
	}
	if head, summary := strings.Index(body, `<div class="page-head">`), strings.Index(body, `<div class="area-summary `); head > at || at > summary {
		t.Errorf("box at %d, want between the heading at %d and the summary at %d", at, head, summary)
	}
	if strings.Contains(fetch(t, rr, "/embed/area/sofia").Body.String(), "weather-warnings") {
		t.Error("the embed has a warnings box")
	}
}

func TestMeteoAlarmIsNamedInFooterAboutAndTerms(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, wants := range map[string][]string{
		"/":                  {`<a href="https://www.meteoalarm.org" rel="noopener noreferrer">Предупреждения за времето от MeteoAlarm<`},
		"/en/":               {`<a href="https://www.meteoalarm.org" rel="noopener noreferrer">MeteoAlarm weather warnings<`},
		"/about-the-data":    {"Предупреждения за времето, издадени от НИМХ, чрез MeteoAlarm (CC BY 4.0)."},
		"/en/about-the-data": {"Weather warnings issued by NIMH, via MeteoAlarm (CC BY 4.0)."},
		"/open-data":         {"Предупрежденията за времето са издадени от НИМХ, идват чрез MeteoAlarm и са под CC BY 4.0."},
		"/en/open-data":      {"Weather warnings are issued by NIMH, come through MeteoAlarm and are under CC BY 4.0."},
		"/about":             {"вятърът, предупрежденията за времето и границите на областите са включени"},
		"/en/about":          {"wind, weather warnings and province outlines are on at first."},
		"/terms": {
			"<li>предупреждения за времето, издадени от Националния институт по метеорология и хидрология (НИМХ), чрез MeteoAlarm</li>",
			"Предупрежденията за времето от MeteoAlarm са под лиценз CC BY 4.0.",
			"Copernicus, Open-Meteo, OpenStreetMap, NASA, НИМХ или MeteoAlarm,",
		},
		"/en/terms": {
			"<li>weather warnings issued by the National Institute of Meteorology and Hydrology (NIMH), via MeteoAlarm</li>",
			"MeteoAlarm weather warnings are under CC BY 4.0.",
			"Copernicus, Open-Meteo, OpenStreetMap, NASA, NIMH or MeteoAlarm,",
		},
	} {
		body := html.UnescapeString(fetch(t, rr, path).Body.String())
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
	}
}
