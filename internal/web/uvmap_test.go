package web_test

import (
	"html"
	"strings"
	"testing"
)

func TestHomeMapCarriesTheUVLayer(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, want := range map[string][]string{
		"/": {`data-uv-layer="true"`, `data-uv-href="/uv"`,
			`data-t-uv-toggle="UV индекс"`, `data-t-uv-legend="UV индекс, най-високо днес"`,
			`data-t-uv-credit="Данни: Open-Meteo.com (CC BY 4.0)"`,
			`data-t-uv-level-0="0 до 2, нисък"`, `data-t-uv-level-1="3 до 5, умерен"`, `data-t-uv-level-2="6 до 7, висок"`,
			`data-t-uv-level-3="8 до 10, много висок"`, `data-t-uv-level-4="11 и повече, екстремен"`,
			`data-t-uv-info-label="Какво значи UV индексът"`, `data-t-uv-info-title="UV индекс, прогноза за днес"`,
			`data-t-uv-info-body="Числото е най-високата прогнозна стойност за деня в центъра на областта. При стойност 3 и повече СЗО препоръчва защита."`,
			`data-t-uv-info-note="Това е прогноза от модел. Не е измерване и не е медицински съвет."`,
			`data-t-uv-info-link="Какво значи UV индексът"`},
		"/en/": {`data-uv-layer="true"`, `data-uv-href="/en/uv"`,
			`data-t-uv-toggle="UV index"`, `data-t-uv-legend="UV index, highest today"`,
			`data-t-uv-credit="Data: Open-Meteo.com (CC BY 4.0)"`,
			`data-t-uv-level-0="0 to 2, low"`, `data-t-uv-level-1="3 to 5, moderate"`, `data-t-uv-level-2="6 to 7, high"`,
			`data-t-uv-level-3="8 to 10, very high"`, `data-t-uv-level-4="11 and above, extreme"`,
			`data-t-uv-info-label="What the UV index means"`, `data-t-uv-info-title="UV index, forecast for today"`,
			`data-t-uv-info-body="The number is the highest forecast value of the day at the centre of the province. WHO recommends protection at 3 and above."`,
			`data-t-uv-info-note="This is a model forecast. It is not a measurement and not medical advice."`,
			`data-t-uv-info-link="What the UV index means"`},
	} {
		body := html.UnescapeString(fetch(t, rr, path).Body.String())
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %s", path, w)
			}
		}
	}
	for _, path := range []string{"/area/sofia", "/embed/area/sofia"} {
		if strings.Contains(fetch(t, rr, path).Body.String(), "data-uv-layer") {
			t.Errorf("%s: the UV layer is for the home map only", path)
		}
	}
}

func TestUVTextsOnOtherPages(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, want := range map[string][]string{
		"/areas": {`<a href="/uv">UV индекс днес</a></li>
        <li><a href="/pollen">Прашец днес</a></li>
      </ul>`, ">Open-Meteo вятър и UV индекс<"},
		"/en/areas": {`<a href="/en/uv">UV index today</a></li>
        <li><a href="/en/pollen">Pollen today</a></li>
      </ul>`, ">Open-Meteo wind and UV index<"},
		"/licences":    {"обобщени по райони от Канарче. Прогноза за UV индекса, обобщена по райони от Канарче. "},
		"/en/licences": {"aggregated per area by Kanarche. UV index forecast, summarised per area by Kanarche. "},
		"/terms":       {"Данните за вятъра и UV индекса от Open-Meteo, прогнозите за прашец"},
		"/en/terms":    {"Open-Meteo wind and UV index data, the CAMS pollen, PM10 and Saharan dust forecasts"},
		"/about":       {"Прашецът, UV индексът, пожарите, водите за къпане, неактивните и неизправните станции са изключени, докато не ги поискате."},
		"/en/about":    {"Pollen, the UV index, fires, bathing water, inactive stations and faulty stations stay off until you ask for them."},
	} {
		body := html.UnescapeString(fetch(t, rr, path).Body.String())
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %q", path, w)
			}
		}
	}
}
