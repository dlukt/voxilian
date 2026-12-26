-- name: RuntimeDatabaseOwner :one
-- Granting rights is a release operation reserved to the owner of the
-- database and every game relation, even if a delegate has grant options.
SELECT current_database()::text AS db
WHERE current_schema() = 'public'
  AND EXISTS (SELECT 1 FROM pg_catalog.pg_database
              WHERE datname=current_database() AND pg_get_userbyid(datdba)=current_user)
  AND (SELECT count(*) FROM pg_catalog.pg_class
       WHERE relnamespace='public'::regnamespace
         AND relname=ANY(sqlc.arg(relations)::text[])
         AND pg_get_userbyid(relowner)=current_user) = cardinality(sqlc.arg(relations)::text[]);

-- name: RuntimeLoginOK :one
-- The owner checks the target from its own connection after GRANT.
-- Startup additionally requires an actual login, even if SET ROLE was used.
SELECT EXISTS (
    SELECT 1 FROM pg_catalog.pg_roles r
    WHERE r.rolname::text=sqlc.arg(login)::text
      AND (NOT sqlc.arg(connected)::boolean
           OR (r.rolname=current_user AND r.rolname=session_user))
      AND current_schema()='public'
      AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreaterole OR r.rolcreatedb
                               OR r.rolreplication OR r.rolbypassrls)
      AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members m WHERE m.member=r.oid)
      AND has_database_privilege(r.oid,current_database(),'CONNECT')
      AND NOT has_database_privilege(r.oid,current_database(),
          'CREATE, CONNECT WITH GRANT OPTION, TEMPORARY WITH GRANT OPTION')
      AND has_schema_privilege(r.oid,'public','USAGE')
      AND NOT has_schema_privilege(r.oid,'public','CREATE, USAGE WITH GRANT OPTION')
      AND NOT EXISTS (
          SELECT 1 FROM pg_catalog.pg_class c
          JOIN pg_catalog.pg_depend d ON d.classid='pg_class'::regclass AND d.objid=c.oid
          JOIN pg_catalog.pg_class t ON d.refclassid='pg_class'::regclass AND d.refobjid=t.oid
          WHERE c.relkind='S' AND d.deptype IN ('a','i')
            AND t.relnamespace='public'::regnamespace AND t.relname=ANY(sqlc.arg(relations)::text[])
            AND has_sequence_privilege(r.oid,c.oid,'SELECT, UPDATE, USAGE')
      )
) AS ok;

-- name: RuntimeGrantsOK :one
-- Check effective access including grants to PUBLIC, per-column rights
-- and grant options. Missing objects never satisfy the group count.
SELECT (SELECT count(*) FROM pg_catalog.pg_class c
        JOIN pg_catalog.pg_roles r ON r.rolname::text=sqlc.arg(login)::text
        WHERE c.relnamespace='public'::regnamespace
          AND c.relname=ANY(sqlc.arg(relations)::text[])
          AND has_table_privilege(r.oid,c.oid,'SELECT')
          AND has_table_privilege(r.oid,c.oid,'INSERT')=sqlc.arg(can_insert)::boolean
          AND has_table_privilege(r.oid,c.oid,'UPDATE')=sqlc.arg(can_update)::boolean
          AND has_table_privilege(r.oid,c.oid,'DELETE')=sqlc.arg(can_delete)::boolean
          AND has_any_column_privilege(r.oid,c.oid,'INSERT')=sqlc.arg(can_insert)::boolean
          AND has_any_column_privilege(r.oid,c.oid,'UPDATE')=sqlc.arg(can_update)::boolean
          AND NOT has_any_column_privilege(r.oid,c.oid,
               'SELECT WITH GRANT OPTION, INSERT WITH GRANT OPTION, UPDATE WITH GRANT OPTION, REFERENCES')
          AND NOT has_table_privilege(r.oid,c.oid,
               'DELETE WITH GRANT OPTION, TRUNCATE, TRIGGER, MAINTAIN')
       )=cardinality(sqlc.arg(relations)::text[]) AS ok;
