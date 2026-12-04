-- Roles imported from an engineering-knowledge manifest keep their source identity.
-- The role name stays the primary key because agents reference it; stable_id is
-- the manifest entry ID and lets a later sync update a role in place.
-- Table purpose: Team roles. Example {"name":"Developer","origin":"IMPORTED","stable_id":"roles.developer.ROLE.md"}.
ALTER TABLE roles ADD COLUMN origin TEXT NOT NULL DEFAULT 'CUSTOM' CHECK (origin IN ('CUSTOM', 'IMPORTED')); -- Who owns the text: the Director (CUSTOM, editable) or a knowledge source (IMPORTED, read-only); example 'IMPORTED'.
ALTER TABLE roles ADD COLUMN source_id TEXT NOT NULL DEFAULT ''; -- Manifest pack ID of an imported role; empty for CUSTOM, example 'engineering-knowledge'.
ALTER TABLE roles ADD COLUMN stable_id TEXT NOT NULL DEFAULT ''; -- Manifest entry ID of an imported role; empty for CUSTOM, example 'roles.developer.ROLE.md'.
ALTER TABLE roles ADD COLUMN version TEXT NOT NULL DEFAULT ''; -- Pack version at the last sync; example '1.0.0'.
ALTER TABLE roles ADD COLUMN revision TEXT NOT NULL DEFAULT ''; -- Source revision at the last sync; empty when the source is not a Git checkout, example '4a278a7f1ee2d0ec195b18419e8b12e7e23eda75'.
ALTER TABLE roles ADD COLUMN checksum TEXT NOT NULL DEFAULT ''; -- Hex SHA-256 of the imported document; example 'e3b0c44298fc1c14'.
ALTER TABLE roles ADD COLUMN retired INTEGER NOT NULL DEFAULT 0 CHECK (retired IN (0, 1)); -- 1 when the source no longer lists this role but an agent still uses it; example 0.
CREATE UNIQUE INDEX uq_roles_imported_identity ON roles (source_id, stable_id) WHERE origin = 'IMPORTED';
