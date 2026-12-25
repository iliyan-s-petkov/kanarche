-- +goose Up

-- A town is a settlement that is not a provincial capital. It opens at the city zoom.
ALTER TABLE area DROP CONSTRAINT area_kind_check;
ALTER TABLE area ADD CONSTRAINT area_kind_check
    CHECK (kind IN ('city', 'town', 'oblast', 'neighbourhood', 'country'));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION area_derive_presentation() RETURNS trigger AS $$
BEGIN
    NEW.centroid := ST_Centroid(NEW.geom);
    NEW.default_zoom := CASE NEW.kind
        WHEN 'country'       THEN 7
        WHEN 'oblast'        THEN 9
        WHEN 'city'          THEN 11
        WHEN 'town'          THEN 11
        WHEN 'neighbourhood' THEN 13
    END;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose Down

-- Fails while town rows exist. Delete them by hand first.
ALTER TABLE area DROP CONSTRAINT area_kind_check;
ALTER TABLE area ADD CONSTRAINT area_kind_check
    CHECK (kind IN ('city', 'oblast', 'neighbourhood', 'country'));
-- The 'town' branch of area_derive_presentation is harmless and stays.
