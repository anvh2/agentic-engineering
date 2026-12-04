package coordination

import "slices"

var taskTransitions = map[TaskStatus][]TaskStatus{
	TaskOpen:       {TaskInProgress},
	TaskInProgress: {TaskOpen, TaskInProgress, TaskBlocked, TaskSubmitted},
	TaskBlocked:    {TaskOpen, TaskInProgress, TaskBlocked, TaskSubmitted},
	TaskSubmitted: {
		TaskOpen,
		TaskInProgress,
		TaskBlocked,
		TaskSubmitted,
		TaskAccepted,
		TaskRejected,
	},
	TaskRejected: {TaskOpen, TaskInProgress, TaskBlocked, TaskSubmitted},
}

func (t Task) CanTransition(next TaskStatus) bool {
	return slices.Contains(taskTransitions[t.Status], next)
}
