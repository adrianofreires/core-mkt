-- Runs after 01-bootstrap.sql creates the roles: replaces the passwords of development, which are public.
\set ON_ERROR_STOP 1
\getenv migrator MIGRATOR_PASSWORD
\getenv app APP_PASSWORD
\getenv control CONTROL_PASSWORD
ALTER ROLE erp_migrator PASSWORD :'migrator';
ALTER ROLE erp_app PASSWORD :'app';
ALTER ROLE erp_control PASSWORD :'control';
