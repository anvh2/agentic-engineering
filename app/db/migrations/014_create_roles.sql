-- User-managed Team roles and their instruction text.
CREATE TABLE roles (
  name TEXT PRIMARY KEY, -- Role label; example 'Developer'.
  instructions TEXT NOT NULL -- Role instructions; example 'Verify changes before delivery'.
);
