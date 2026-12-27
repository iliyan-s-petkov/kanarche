package web_test

import (
	"strings"
	"testing"

	"kanarche.eu/internal/i18n"
)

// Owner approved legal limit copy (OP 736, 759).
func TestLegalLimitsCopy(t *testing.T) {
	rr := renderer(t, fixture(t))
	cat, err := i18n.Load()
	if err != nil {
		t.Fatalf("i18n.Load: %v", err)
	}
	ends := []struct{ lang, key, want string }{
		{"bg", "pm25.who.body", "насоките на СЗО. Законовите норми са други. От 12 декември 2026 г. те са в Директива (ЕС) 2024/2881 и в Наредба № 12 от 2010 г. Сега нормата за ФПЧ2.5 е 25 µg/m³ средногодишно. От 1 януари 2030 г. тя става 10 µg/m³ средногодишно и 25 µg/m³ средноденонощно, с до 18 превишения в годината. Проверявайте нормите в официалните източници."},
		{"en", "pm25.who.body", "as the WHO guideline. Legal limits are different. From 12 December 2026 they are set in Directive (EU) 2024/2881 and in Bulgarian Ordinance No. 12 of 2010. The PM2.5 limit is now 25 µg/m³ as a yearly average. From 1 January 2030 it becomes 10 µg/m³ yearly and 25 µg/m³ over 24 hours, with up to 18 exceedances a year. Check the limits in the official sources."},
		{"bg", "pm10.who.body", "насоките на СЗО. Законовите норми са други. От 12 декември 2026 г. те са в Директива (ЕС) 2024/2881 и в Наредба № 12 от 2010 г. Сега нормата за ФПЧ10 е 50 µg/m³ средноденонощно, с до 35 превишения в годината, и 40 µg/m³ средногодишно. От 1 януари 2030 г. тя става 45 µg/m³ средноденонощно, с до 18 превишения, и 20 µg/m³ средногодишно. Проверявайте нормите в официалните източници."},
		{"en", "pm10.who.body", "as the WHO guideline. Legal limits are different. From 12 December 2026 they are set in Directive (EU) 2024/2881 and in Bulgarian Ordinance No. 12 of 2010. The PM10 limit is now 50 µg/m³ over 24 hours, with up to 35 exceedances a year, and 40 µg/m³ as a yearly average. From 1 January 2030 it becomes 45 µg/m³ over 24 hours, with up to 18 exceedances, and 20 µg/m³ yearly. Check the limits in the official sources."},
		{"bg", "air_pollution.health.body3", "Законовите норми са други. Те са в Директива (ЕС) 2024/2881 и в Наредба № 12 от 2010 г. Директивата замени Директива 2008/50/ЕО на 12 декември 2026 г. По-строгите ѝ норми за ФПЧ се прилагат от 1 януари 2030 г. Тази страница не е медицински съвет. Ако имате въпроси за собственото си здраве, говорете с лекар."},
		{"en", "air_pollution.health.body3", "Legal limits are different. They are set in Directive (EU) 2024/2881 and in Bulgarian Ordinance No. 12 of 2010. The directive replaced Directive 2008/50/EC on 12 December 2026. Its stricter PM limits apply from 1 January 2030. This page is not medical advice. If you have questions about your own health, talk to a doctor."},
		{"bg", "air_pollution.faq.a3", "СЗО препоръчва средноденонощно ФПЧ2.5 до 15 µg/m³ и ФПЧ10 до 45 µg/m³. Това са препоръчителни стойности. Те не са задължителни по закон. Законовите норми са в Директива (ЕС) 2024/2881 и в Наредба № 12 от 2010 г. Сега за ФПЧ10 нормата е 50 µg/m³ средноденонощно, с до 35 превишения в годината. За ФПЧ2.5 тя е 25 µg/m³ средногодишно. От 1 януари 2030 г. нормите стават по-строги."},
		{"en", "air_pollution.faq.a3", "The WHO recommends a 24-hour average of no more than 15 µg/m³ for PM2.5 and 45 µg/m³ for PM10. These are guideline values. They are not legally binding. Legal limits are set in Directive (EU) 2024/2881 and Bulgarian Ordinance No. 12 of 2010. The PM10 limit is now 50 µg/m³ over 24 hours, with up to 35 exceedances a year. The PM2.5 limit is 25 µg/m³ as a yearly average. The limits become stricter from 1 January 2030."},
		{"bg", "air_pollution.faq.a15", "средногодишната норма за ФПЧ2.5 е 10 µg/m³. За ФПЧ10 тя е 20 µg/m³. Средноденонощната норма е 25 µg/m³ за ФПЧ2.5 и 45 µg/m³ за ФПЧ10. Всяка от двете дневни норми може да бъде превишена до 18 пъти в годината. Една държава може да отложи срока за отделна зона до 2035 г. или до 2040 г., ако изпълни условията на директивата. Нормите се проверяват по данни от официалните станции."},
	}
	for _, c := range ends {
		if got := cat.T(c.lang, c.key); !strings.HasSuffix(got, c.want) {
			t.Errorf("%s %s = %q, want ending %q", c.lang, c.key, got, c.want)
		}
	}
	// a3 no longer names Directive 2008/50/EC, so its source line must not link it.
	for _, path := range []string{"/air-pollution", "/en/air-pollution"} {
		if body := fetch(t, rr, path).Body.String(); strings.Contains(body, "CELEX:32008L0050") {
			t.Errorf("%s: still links Directive 2008/50/EC", path)
		}
	}
}
