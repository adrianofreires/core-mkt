-- Core MKT PostgreSQL 16+ Bootstrap (ADR-02 / EM-35)
-- Executed automatically on first initialization of the local dev container and CI.
-- For production/VPS deployments, rotate passwords and run with superuser. Running it again is safe, and a new
-- version may need it: deploy/ does it in every update.

-- 1. Lock down public schema: zero tables may be created in `public`.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;

-- 2. Least-privilege roles (migrator vs. runtime app vs. super admin control plane)
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_migrator') THEN
    CREATE ROLE erp_migrator
      LOGIN
      PASSWORD 'erp_migrator_dev_only'
      NOSUPERUSER
      NOCREATEDB;
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_app') THEN
    CREATE ROLE erp_app
      LOGIN
      PASSWORD 'erp_app_dev_only'
      NOSUPERUSER
      NOCREATEDB
      NOCREATEROLE
      NOBYPASSRLS;
  END IF;

  -- Super admin control plane (EM-40): a separate login so that the application can never reach it.
  -- It receives no default privileges; Core migrations grant it tenants, domains, and identities only.
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_control') THEN
    CREATE ROLE erp_control
      LOGIN
      PASSWORD 'erp_control_dev_only'
      NOSUPERUSER
      NOCREATEDB
      NOCREATEROLE
      NOBYPASSRLS;
  END IF;

  -- What every module may read from the Core (EM-74). Nobody logs in with it: Core migrations grant it a few
  -- tables, and the role of each module, such as erp_mod_projects, is a member of it.
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_module') THEN
    CREATE ROLE erp_module NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
END
$$;

-- erp_migrator creates the role of each module. In PostgreSQL 16, CREATEROLE reaches only the roles that it
-- created itself, and never gives more than erp_migrator has.
ALTER ROLE erp_migrator CREATEROLE;
GRANT erp_module TO erp_migrator WITH ADMIN TRUE, INHERIT FALSE, SET FALSE;

-- 3. Allow connecting to the database; allow erp_migrator to create module/pack schemas (mod_*, pack_*)
--    while keeping `public` locked down and `erp_app` strictly DML-only.
DO $$
BEGIN
  EXECUTE format('GRANT CONNECT ON DATABASE %I TO erp_migrator, erp_app, erp_control', current_database());
  EXECUTE format('GRANT CREATE ON DATABASE %I TO erp_migrator', current_database());
END
$$;

-- 4. Governed schemas owned by erp_migrator
CREATE SCHEMA IF NOT EXISTS framework AUTHORIZATION erp_migrator;
CREATE SCHEMA IF NOT EXISTS core AUTHORIZATION erp_migrator;

-- 5. Runtime usage grants (zero DDL for erp_app)
GRANT USAGE ON SCHEMA framework, core TO erp_app;
GRANT USAGE ON SCHEMA core TO erp_control, erp_module;

-- 6. Automatic DML inheritance for future tables/sequences created by erp_migrator (EM-35)
ALTER DEFAULT PRIVILEGES FOR ROLE erp_migrator IN SCHEMA framework
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO erp_app;
ALTER DEFAULT PRIVILEGES FOR ROLE erp_migrator IN SCHEMA framework
  GRANT USAGE, SELECT ON SEQUENCES TO erp_app;

ALTER DEFAULT PRIVILEGES FOR ROLE erp_migrator IN SCHEMA core
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO erp_app;
ALTER DEFAULT PRIVILEGES FOR ROLE erp_migrator IN SCHEMA core
  GRANT USAGE, SELECT ON SEQUENCES TO erp_app;

-- 7. Pin default search_path to framework as defense-in-depth alongside DSN search_path=framework
ALTER ROLE erp_migrator SET search_path = framework;
ALTER ROLE erp_app SET search_path = framework;
ALTER ROLE erp_control SET search_path = core;
