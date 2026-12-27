package web

import "encoding/json"

// favouriteTexts are the favourites.* keys the list reads.
var favouriteTexts = []string{
	"title", "first", "note", "name", "name_hint", "save", "up", "rename", "remove",
	"added", "removed", "moved", "empty", "full", "unsaved",
}

// FavouritesAttr is what the list of favourites needs, as one JSON attribute; empty on the embed.
// The attribute is data-starred: html/template takes a name with "uri" in it, as in "favourites", for a URL.
func (p PageData) FavouritesAttr() (string, error) {
	if p.noFavourites {
		return "", nil
	}
	t := make(map[string]string, len(favouriteTexts))
	for _, k := range favouriteTexts {
		t[k] = p.T("favourites." + k)
	}
	b, err := json.Marshal(map[string]any{"home": p.Path("/"), "t": t})
	return string(b), err
}
