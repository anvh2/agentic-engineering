-- Explicit exclusions only; absence means INHERIT. Example: Developer / CLAUDE / comfy.
-- Role identity follows the existing roles.name contract; deletion removes preferences.
CREATE TABLE role_skill_preferences (
    role_name TEXT NOT NULL REFERENCES roles(name) ON DELETE CASCADE,
    harness TEXT NOT NULL CHECK (harness IN ('CLAUDE', 'CODEX')),
    skill_name TEXT NOT NULL CHECK (length(skill_name) BETWEEN 1 AND 128),
    PRIMARY KEY (role_name, harness, skill_name)
);
