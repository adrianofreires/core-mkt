-- Taking an import back deletes what came with it, except what someone has used since (EM-62). A private
-- note counts, and the person who takes the import back cannot see it: the module only asks whether there
-- is one, inside sdk.Tx.WholeAgency, and never shows it.
CREATE POLICY notes_exist ON notes FOR SELECT TO erp_app
    USING (core.rls_actor() = 'system');

-- An import may bring thousands of tasks, and PostgreSQL runs a function that reads a table from the start
-- for each row. The policies now have the rules of sees_task in themselves, where a project is looked for
-- once, and only a part whose own people do not show it asks for its main task.
CREATE FUNCTION sees_whole(parent UUID) RETURNS BOOLEAN LANGUAGE sql STABLE AS
$$
    SELECT EXISTS (SELECT 1 FROM mod_projects.tasks t WHERE t.id = $1)
$$;

ALTER POLICY tasks_select ON tasks
    USING (core.rls_actor() = 'system' OR core.rls_actor() = 'agency_member' AND (
        everyone OR created_by = core.rls_user_id()
        OR core.rls_membership_id() = ANY(people) OR core.rls_membership_id() = ANY(followers)
        OR (client_id IS NOT NULL AND core.rls_in_scope(client_id, created_by, '{}'))
        OR (project_id IS NOT NULL AND project_id IN (SELECT p.id FROM projects p))
        OR (parent_id IS NOT NULL AND sees_whole(parent_id))));
ALTER POLICY tasks_update ON tasks
    USING (core.rls_actor() = 'system' OR core.rls_actor() = 'agency_member' AND (
        everyone OR created_by = core.rls_user_id()
        OR core.rls_membership_id() = ANY(people) OR core.rls_membership_id() = ANY(followers)
        OR (client_id IS NOT NULL AND core.rls_in_scope(client_id, created_by, '{}'))
        OR (project_id IS NOT NULL AND project_id IN (SELECT p.id FROM projects p))
        OR (parent_id IS NOT NULL AND sees_whole(parent_id))))
    WITH CHECK (core.rls_actor() = 'system' OR core.rls_actor() = 'agency_member' AND (
        everyone OR created_by = core.rls_user_id()
        OR core.rls_membership_id() = ANY(people) OR core.rls_membership_id() = ANY(followers)
        OR (client_id IS NOT NULL AND core.rls_in_scope(client_id, created_by, '{}'))
        OR (project_id IS NOT NULL AND project_id IN (SELECT p.id FROM projects p))
        OR (parent_id IS NOT NULL AND sees_whole(parent_id))));
ALTER POLICY tasks_delete ON tasks
    USING (core.rls_actor() = 'system' OR core.rls_actor() = 'agency_member' AND (
        everyone OR created_by = core.rls_user_id()
        OR core.rls_membership_id() = ANY(people) OR core.rls_membership_id() = ANY(followers)
        OR (client_id IS NOT NULL AND core.rls_in_scope(client_id, created_by, '{}'))
        OR (project_id IS NOT NULL AND project_id IN (SELECT p.id FROM projects p))
        OR (parent_id IS NOT NULL AND sees_whole(parent_id))));
DROP FUNCTION sees_task(UUID, UUID, UUID, UUID[], UUID[], BOOLEAN, UUID);
DROP FUNCTION sees_task(UUID, UUID, UUID, UUID[], UUID[], BOOLEAN);
