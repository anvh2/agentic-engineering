-- Recover group assignments retained in the canonical agent configuration.
-- A nonempty normalized assignment is authoritative; an explicit empty assignment
-- saved by the current writer also has an empty configuration array.
UPDATE agents
SET assigned_groups = json_extract(configuration, '$.assignedGroups')
WHERE assigned_groups = '[]'
  AND json_type(configuration, '$.assignedGroups') = 'array'
  AND json_array_length(configuration, '$.assignedGroups') > 0;
