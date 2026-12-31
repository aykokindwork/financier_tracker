-- +goose Up
-- value: сколько тенге стоит одна единица валюты. Курс на прошедшую дату не меняется, поэтому UPDATE не нужен.
CREATE TABLE rates (
    rate_date DATE    NOT NULL,
    code      TEXT    NOT NULL,
    value     NUMERIC NOT NULL,
    PRIMARY KEY (rate_date, code),
    CONSTRAINT rates_code_fmt CHECK (code ~ '^[A-Z]{3}$'),
    CONSTRAINT rates_value_positive CHECK (value > 0)
);

-- +goose Down
DROP TABLE rates;
