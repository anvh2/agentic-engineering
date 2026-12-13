-- A role name is one namespace whatever its letter case: Developer and
-- developer are the same role. Roles that differ only in case are merged into
-- one, and a unique index keeps it that way.
--
-- Nothing a Director wrote is dropped:
--   * The kept role is the custom role whose instructions say something the
--     imported one does not, otherwise the imported role (its text is the
--     knowledge source's and comes back with the next sync), otherwise the
--     custom role the most agents use.
--   * Instructions of the other custom roles that differ from the kept
--     custom role's are appended to it, separated by a blank line.
--   * Agents that named another spelling take the kept one, in the column and in
--     their stored profile; skill preferences move to the kept role.
-- What was merged is counted in the upgrade report.

CREATE TEMP TABLE IF NOT EXISTS upgrade_removed (item TEXT PRIMARY KEY, amount REAL NOT NULL);

CREATE TEMP TABLE role_rank AS
  SELECT r.name AS name, lower(r.name) AS key, r.origin AS origin, r.instructions AS instructions,
    CASE WHEN r.origin = 'CUSTOM' AND trim(r.instructions) <> ''
              AND NOT EXISTS (SELECT 1 FROM roles i WHERE lower(i.name) = lower(r.name)
                              AND i.origin = 'IMPORTED' AND trim(i.instructions) = trim(r.instructions)) THEN 0
         WHEN r.origin = 'IMPORTED' THEN 1 ELSE 2 END AS priority,
    (SELECT count(*) FROM agents a WHERE a.role = r.name) AS agents
  FROM roles r
  WHERE lower(r.name) IN (SELECT lower(name) FROM roles GROUP BY lower(name) HAVING count(*) > 1);

CREATE TEMP TABLE role_kept AS
  SELECT g.key AS key,
    (SELECT k.name FROM role_rank k WHERE k.key = g.key
      ORDER BY k.priority, k.agents DESC, length(k.instructions) DESC, k.name LIMIT 1) AS name
  FROM (SELECT DISTINCT key FROM role_rank) g;

CREATE TEMP TABLE role_appended AS
  SELECT kept.name AS name, char(10, 10) || o.instructions AS text
  FROM role_rank o
  JOIN role_kept kept ON kept.key = o.key
  JOIN roles base ON base.name = kept.name
  WHERE o.name <> kept.name AND o.origin = 'CUSTOM' AND base.origin = 'CUSTOM'
    AND trim(o.instructions) <> '' AND trim(o.instructions) <> trim(base.instructions)
  GROUP BY kept.name, trim(o.instructions)
  ORDER BY kept.name, min(o.name);

INSERT INTO upgrade_removed
  SELECT 'mergedDuplicateRoles', count(*) FROM role_rank WHERE name NOT IN (SELECT name FROM role_kept) HAVING count(*) > 0;
INSERT INTO upgrade_removed
  SELECT 'appendedRoleInstructions', count(*) FROM role_appended HAVING count(*) > 0;
INSERT INTO upgrade_removed
  SELECT 'renamedAgentRoles', count(*) FROM agents
  WHERE lower(role) IN (SELECT key FROM role_kept) AND role NOT IN (SELECT name FROM role_kept) HAVING count(*) > 0;

UPDATE roles SET instructions = instructions || (SELECT group_concat(text, '') FROM role_appended a WHERE a.name = roles.name)
  WHERE name IN (SELECT name FROM role_appended);

UPDATE agents
  SET configuration = json_set(configuration, '$.role', (SELECT k.name FROM role_kept k WHERE k.key = lower(agents.role))),
      role = (SELECT k.name FROM role_kept k WHERE k.key = lower(agents.role))
  WHERE lower(role) IN (SELECT key FROM role_kept) AND role NOT IN (SELECT name FROM role_kept);

INSERT OR IGNORE INTO role_skill_preferences(role_name, harness, skill_name)
  SELECT k.name, p.harness, p.skill_name FROM role_skill_preferences p
  JOIN role_kept k ON k.key = lower(p.role_name) WHERE p.role_name <> k.name;
DELETE FROM role_skill_preferences
  WHERE lower(role_name) IN (SELECT key FROM role_kept) AND role_name NOT IN (SELECT name FROM role_kept);

DELETE FROM roles WHERE lower(name) IN (SELECT key FROM role_kept) AND name NOT IN (SELECT name FROM role_kept);

DROP TABLE role_appended;
DROP TABLE role_kept;
DROP TABLE role_rank;

-- A role name is unique whatever its letter case; serves WHERE name = ? COLLATE NOCASE.
CREATE UNIQUE INDEX uq_roles_name_nocase ON roles(name COLLATE NOCASE);
