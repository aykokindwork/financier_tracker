-- +goose Up
-- Запрос на сброс пароля, по одному на почту. Почты без аккаунта тоже попадают сюда: так ответ
-- на запрос одинаковый и по времени. Такие строки отправщик удаляет сразу, без письма.
CREATE TABLE password_resets (
    email        TEXT        PRIMARY KEY,
    requested_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    send_after   TIMESTAMPTZ DEFAULT now(),   -- когда отправлять письмо, NULL: уже отправлено
    token_hash   BYTEA       UNIQUE,          -- сам код есть только в письме
    expires_at   TIMESTAMPTZ
);

-- +goose Down
DROP TABLE password_resets;
