import json
import pathlib
import sqlite3
import tempfile
import unittest
from observer import observe


class ObserverTest(unittest.TestCase):
    def test_terminal_snapshot_is_read_only_and_redacted(self):
        with tempfile.TemporaryDirectory() as directory:
            db = pathlib.Path(directory) / "fixture.sqlite"
            with sqlite3.connect(db) as connection:
                connection.execute("CREATE TABLE executions(uid,phase,version,checkpoint,created_at,updated_at)")
                connection.execute("INSERT INTO executions VALUES(?,?,?,?,?,?)", (
                    "e1", "IN_REVIEW", 2, json.dumps({"view": {"messages": ["secret"], "runs": [
                        {"turnId": "t1", "finalText": "secret", "context": {"phasePromptBytes": 100}}
                    ]}}), "2026-12-02T00:00:00Z", "2026-12-02T00:00:05Z"))
            before = db.read_bytes()
            output = pathlib.Path(directory) / "summary.jsonl"
            summary = observe(db, "e1", output)
            self.assertTrue(summary["terminal"])
            self.assertEqual(summary["durationSeconds"], 5)
            self.assertNotIn("secret", output.read_text())
            self.assertEqual(before, db.read_bytes())
            self.assertEqual(output.stat().st_mode & 0o777, 0o600)


if __name__ == "__main__":
    unittest.main()
