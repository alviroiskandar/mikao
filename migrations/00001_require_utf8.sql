-- Names and posts can hold any character, but a database keeps for life
-- the encoding it was created with. Refuse a wrong one while the
-- database is still empty and easy to replace.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
    IF current_setting('server_encoding') <> 'UTF8' THEN
        RAISE EXCEPTION 'the database has the encoding %, but mikao needs UTF8',
            current_setting('server_encoding');
    END IF;
END
$$;
-- +goose StatementEnd
