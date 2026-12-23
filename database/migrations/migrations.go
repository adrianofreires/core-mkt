package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000001_create_sessions_table", Run: createSessionsTable},
	{Name: "0001_01_01_000002_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000003_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_23_150000_drop_starter_users_table", Run: dropStarterUsersTable},
}
