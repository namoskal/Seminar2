CREATE DATABASE seminar1
  WITH TEMPLATE template0
       ENCODING 'UTF8'
       LC_COLLATE 'ru_RU.UTF-8'
       LC_CTYPE   'ru_RU.UTF-8';

-- Пользователь приложения
CREATE ROLE appuser LOGIN PASSWORD 'P@s$w0rd<>*';

-- Разрешить подключение к БД
GRANT CONNECT ON DATABASE seminar1 TO appuser;

-- Дать USAGE на схему public в этой БД
\connect seminar1
GRANT USAGE ON SCHEMA public TO appuser;
