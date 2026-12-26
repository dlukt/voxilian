-- +goose Up
-- FOR SHARE requires UPDATE on a locked column. Perform only the
-- lock-taking reads as the view owner. The game role can be granted
-- SELECT on these views without any write access to the catalog.
CREATE VIEW service_products AS
    SELECT * FROM item_protos ORDER BY id FOR SHARE;

CREATE VIEW service_npcs AS
    SELECT * FROM mob_protos FOR SHARE;

CREATE VIEW service_listings AS
    SELECT * FROM shop_listings FOR SHARE;

-- +goose Down
DROP VIEW service_listings;
DROP VIEW service_npcs;
DROP VIEW service_products;
