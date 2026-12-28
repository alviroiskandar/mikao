-- Runs once, when PostgreSQL starts with an empty volume. mikao gets a user
-- that owns its database and nothing else. The superuser loses its
-- password: it can then log in only from within the container.
\set password `cat /run/secrets/database-password`
CREATE ROLE mikao LOGIN PASSWORD :'password';
CREATE DATABASE mikao OWNER mikao;
ALTER ROLE postgres PASSWORD NULL;
