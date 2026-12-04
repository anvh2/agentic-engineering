package sqlite

import (
	"context"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
)

const taskColumns = `id, objective_id, title, description, status, owner_username, summary, revision, updated_at`

func scanTask(row interface{ Scan(...any) error }) (coordination.Task, error) {
	var task coordination.Task
	err := row.Scan(&task.ID, &task.ObjectiveID, &task.Title, &task.Description, &task.Status,
		&task.Owner, &task.Summary, &task.Revision, scanTime(&task.UpdatedAt))
	return task, missing(err)
}

func (s *Coordination) ListTasks(ctx context.Context, objectiveID string) (_ []coordination.Task, err error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE objective_id = ? ORDER BY created_at, id`, objectiveID)
	if err != nil {
		return nil, err
	}
	defer func() { err = finishRows(rows, "close task rows", err) }()
	tasks := []coordination.Task{}
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func (s *Coordination) FindTask(ctx context.Context, objectiveID, taskID string) (coordination.Task, error) {
	return scanTask(s.queries.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE id = ? AND objective_id = ?`, taskID, objectiveID))
}

func (s *Coordination) InsertTask(ctx context.Context, task coordination.Task) error {
	created := task.UpdatedAt.Format(time.RFC3339Nano)
	_, err := s.queries.ExecContext(ctx, `INSERT INTO tasks(id, objective_id, title, description, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		task.ID, task.ObjectiveID, task.Title, task.Description, task.Status, created, created)
	return err
}

func (s *Coordination) UpdateTask(ctx context.Context, task coordination.Task) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE tasks SET status = ?, owner_username = ?, summary = ?, revision = revision + 1, updated_at = ?
        WHERE id = ? AND revision = ?`, task.Status, task.Owner, task.Summary, task.UpdatedAt.Format(time.RFC3339Nano), task.ID, task.Revision))
}
