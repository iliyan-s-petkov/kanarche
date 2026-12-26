package alert

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/i18n"
	"kanarche.eu/internal/push"
)

const ttl = time.Hour

func message(cat *i18n.Catalogue, lang string, sensorID int64, tag, title, body string) push.Message {
	url := "/#sensor=" + strconv.FormatInt(sensorID, 10)
	// Languages are path prefixes on this site, not a query parameter.
	if lang != i18n.DefaultLang {
		url = "/" + lang + url
	}
	// A map of strings always marshals.
	payload, _ := json.Marshal(map[string]string{"title": title, "body": body, "url": url, "tag": tag})
	return push.Message{Payload: payload, Topic: tag, TTL: ttl}
}

func text(cat *i18n.Catalogue, lang, key string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(cat.T(lang, key))
}

// limitMessage is the alert for one crossed limit.
func limitMessage(cat *i18n.Catalogue, lang string, sensorID int64, metric string, side Side, limit int, r Reading) push.Message {
	// One decimal and a Bulgarian comma, as the site writes readings.
	value := strconv.FormatFloat(r.Value, 'f', 1, 64)
	if lang == i18n.DefaultLang {
		value = strings.Replace(value, ".", ",", 1)
	}
	return message(cat, lang, sensorID, metric,
		text(cat, lang, "alert.push."+string(side)+".title", "{metric}", cat.T(lang, "metric."+metric), "{limit}", strconv.Itoa(limit)),
		text(cat, lang, "alert.push.body", "{sensor}", strconv.FormatInt(sensorID, 10), "{value}", value, "{time}", r.At.In(sofia).Format("15:04")))
}

// TestMessage is what the "send a test" button delivers.
func TestMessage(cat *i18n.Catalogue, lang string, sensorID int64) push.Message {
	return message(cat, lang, sensorID, "test",
		cat.T(lang, "alert.push.test.title"),
		text(cat, lang, "alert.push.test.body", "{sensor}", strconv.FormatInt(sensorID, 10)))
}
