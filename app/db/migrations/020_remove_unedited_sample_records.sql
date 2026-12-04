-- Earlier desktop builds could import their browser sample data. Remove only
-- records that still match that sample exactly; anything edited or used stays.
-- The pre-migration database snapshot keeps the removed rows.

DELETE FROM global_knowledge WHERE kind = 'DOCUMENT' AND (
  (name = 'Engineering principles' AND content = '# Engineering Principles' || char(10, 10) || 'Simplicity first. Evidence over assumptions. Preserve native harnesses.') OR
  (name = 'Working methodology' AND content = '# Working Methodology' || char(10, 10) || 'Discover → design → implement → verify.') OR
  (name = 'Feedback & lessons' AND content = '# Feedback & Lessons' || char(10, 10) || 'Human-approved calibration only.'));

-- A sample project is removed only when no issue or objective uses it and every
-- linked repository is a sample path.
CREATE TEMP TABLE sample_projects AS
SELECT p.id FROM projects p
WHERE ((p.id = 'p1' AND p.name = 'Agentic Engineering' AND p.description = 'Personal AI engineering environment') OR
       (p.id = 'p2' AND p.name = 'Nexora OS' AND p.description = 'AI-native operating system') OR
       (p.id = 'p3' AND p.name = 'CloudFarm' AND p.description = 'Software-first farm and compute platform'))
  AND NOT EXISTS (SELECT 1 FROM issues i WHERE i.project_id = p.id)
  AND NOT EXISTS (SELECT 1 FROM objectives o WHERE o.project_id = p.id)
  AND NOT EXISTS (SELECT 1 FROM project_repositories l JOIN repositories r ON r.id = l.repository_id
    WHERE l.project_id = p.id AND r.local_path NOT IN
      ('~/dev/agentic-engineering', '~/dev/nexora-os', '~/dev/cloudfarm', '~/dev/shared-go-kit'));

DELETE FROM working_projects WHERE project_id IN (SELECT id FROM sample_projects);
DELETE FROM project_repositories WHERE project_id IN (SELECT id FROM sample_projects);
DELETE FROM projects WHERE id IN (SELECT id FROM sample_projects);
DELETE FROM repositories
WHERE local_path IN ('~/dev/agentic-engineering', '~/dev/nexora-os', '~/dev/cloudfarm', '~/dev/shared-go-kit')
  AND NOT EXISTS (SELECT 1 FROM project_repositories l WHERE l.repository_id = repositories.id)
  AND NOT EXISTS (SELECT 1 FROM issues i WHERE i.repository_id = repositories.id)
  AND NOT EXISTS (SELECT 1 FROM working_projects w WHERE w.default_repository_id = repositories.id);
DROP TABLE sample_projects;
