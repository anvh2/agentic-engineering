-- Public idempotency key supplied by the Director's desktop when posting a comment.
-- Legacy comments have no request key. New comments use a UUID such as '00000000-0000-4000-8000-000000000001'.
ALTER TABLE issue_comments ADD COLUMN request_uid VARCHAR(64);
-- Deduplicate INSERT retries and find the original comment WHERE issue_id = ? AND request_uid = ?.
CREATE UNIQUE INDEX idx_issue_comments_issue_id_request_uid
ON issue_comments(issue_id, request_uid) WHERE request_uid IS NOT NULL;
