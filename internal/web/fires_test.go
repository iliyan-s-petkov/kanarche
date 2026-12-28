package web_test

import (
	"html"
	"strings"
	"testing"
)

func TestHomeMapCarriesTheFiresLayer(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, want := range map[string][]string{
		"/": {`data-fires-layer="true"`,
			`data-t-view-fires="Пожари (топлинни сигнали)"`,
			`data-t-fires-note="Топлинни сигнали от спътник за последните 24 часа. Не са потвърдени пожари. Облаците могат да ги скрият. Източник: NASA FIRMS."`,
			`data-t-fires-none="Няма засечени сигнали за последните 24 часа"`,
			`data-t-fires-unavailable="Няма данни за пожари в момента"`,
			`data-t-fires-title="Топлинен сигнал от спътник"`,
			`data-t-fires-detected="Засечен: {time}"`, `data-t-fires-satellite="Спътник: {name}"`,
			`data-t-fires-confidence="Увереност: {level}"`,
			`data-t-fires-confidence-nominal="средна"`, `data-t-fires-confidence-high="висока"`,
			`data-t-fires-power="Мощност на излъчване: {value} MW"`,
			`data-t-fires-not-confirmed="Сигналът не е потвърден пожар. При пожар се обадете на 112."`,
			`data-t-fires-static="На това място сигналите се повтарят. Вероятно е промишлен обект."`,
			`data-t-fires-source="Данни: NASA FIRMS, VIIRS 375 m"`},
		"/en/": {`data-t-view-fires="Fires (heat signals)"`,
			`data-t-fires-note="Satellite heat detections from the last 24 hours. They are not confirmed fires. Clouds can hide them. Source: NASA FIRMS."`,
			`data-t-fires-none="No signals detected in the last 24 hours"`,
			`data-t-fires-unavailable="No fire data right now"`,
			`data-t-fires-title="Satellite heat detection"`,
			`data-t-fires-not-confirmed="This signal is not a confirmed fire. In case of fire call 112."`,
			`data-t-fires-static="Signals repeat at this place. It is probably an industrial site."`},
	} {
		body := html.UnescapeString(fetch(t, rr, path).Body.String())
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %s", path, w)
			}
		}
	}
	for _, path := range []string{"/area/sofia", "/embed/area/sofia"} {
		if strings.Contains(fetch(t, rr, path).Body.String(), "data-fires-layer") {
			t.Errorf("%s: the fires layer is for the home map only", path)
		}
	}
}
