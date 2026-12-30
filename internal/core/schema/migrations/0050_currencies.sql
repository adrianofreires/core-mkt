-- EM-107: an agency may charge in more than one currency. default_currency is the main one, and these are the others, in
-- the order that a choice shows them. Taking one away changes nothing that exists: it only leaves the new choices.
ALTER TABLE core.tenants ADD COLUMN other_currencies TEXT[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT tenants_other_currencies CHECK (
        CARDINALITY(other_currencies) <= 20 AND ARRAY_POSITION(other_currencies, NULL) IS NULL
        AND ARRAY_TO_STRING(other_currencies, ' ') ~ '^([A-Z]{3}( [A-Z]{3})*)?$'
        AND NOT default_currency::text = ANY (other_currencies));
GRANT UPDATE (other_currencies) ON core.tenants TO erp_app; -- As in 0007, erp_app changes only some columns of the agency.

-- A service has one price in each currency, and none is calculated from another. price and currency are the first one, and
-- these are the others: [{"currency": "EUR", "amount": 90000}].
ALTER TABLE core.services ADD COLUMN more_prices JSONB NOT NULL DEFAULT '[]',
    ADD CONSTRAINT services_more_prices CHECK (JSONB_TYPEOF(more_prices) = 'array' AND (bill <> 'share' OR more_prices = '[]'));
