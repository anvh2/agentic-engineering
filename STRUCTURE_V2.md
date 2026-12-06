app/
├── cmd/
│   ├── application.go
│   ├── acceptance.go
│   ├── collaboration.go
│   ├── issues.go
│   ├── native_team.go
│   ├── observability.go
│   ├── wails_bindings.go
│   ├── link_darwin.go
│   ├── seam_agentmock.go
│   └── seam_default.go
│
├── config/
├── frontend/
│
├── internal/
│   ├── modules/
│   │   ├── project/
│   │   │   ├── service.go
│   │   │   ├── repositories.go
│   │   │   ├── configuration.go
│   │   │   └── discovery.go
│   │   │
│   │   ├── team/
│   │   │   ├── service.go
│   │   │   ├── registry.go
│   │   │   ├── roles.go
│   │   │   └── profiles.go
│   │   │
│   │   ├── knowledge/
│   │   │   ├── service.go
│   │   │   ├── source.go
│   │   │   ├── import.go
│   │   │   ├── manifest.go
│   │   │   ├── select.go
│   │   │   ├── materialize.go
│   │   │   └── roles.go
│   │   │
│   │   ├── working/
│   │   │   ├── objectives/
│   │   │   │   ├── service.go
│   │   │   │   ├── planning.go
│   │   │   │   ├── progress.go
│   │   │   │   └── evaluation.go
│   │   │   │
│   │   │   └── issues/
│   │   │       ├── service.go
│   │   │       ├── board.go
│   │   │       ├── assignment.go
│   │   │       ├── lifecycle.go
│   │   │       ├── acceptance.go
│   │   │       ├── comments.go
│   │   │       ├── external_links.go
│   │   │       └── sync.go
│   │   │
│   │   ├── chat/
│   │   │   ├── service.go
│   │   │   ├── history.go
│   │   │   ├── recap.go
│   │   │   └── stream.go
│   │   │
│   │   └── observability/
│   │       ├── service.go
│   │       ├── recorder.go
│   │       ├── ingest.go
│   │       ├── correlation.go
│   │       ├── reconcile.go
│   │       ├── attempt.go
│   │       ├── usage.go
│   │       ├── cost.go
│   │       ├── query.go
│   │       └── projection.go
│   │
│   ├── runtime/
│   │   ├── orchestration/
│   │   │   ├── service.go
│   │   │   ├── workflow.go
│   │   │   ├── dispatcher.go
│   │   │   ├── execution.go
│   │   │   ├── turn.go
│   │   │   ├── phase.go
│   │   │   ├── review.go
│   │   │   ├── recovery.go
│   │   │   ├── checkpoint.go
│   │   │   ├── heartbeat.go
│   │   │   ├── diagnostic.go
│   │   │   └── errors.go
│   │   │
│   │   ├── context/
│   │   │   ├── builder.go
│   │   │   ├── instructions.go
│   │   │   ├── knowledge.go
│   │   │   ├── profile.go
│   │   │   └── handoff.go
│   │   │
│   │   ├── session/
│   │   │   ├── manager.go
│   │   │   ├── lifecycle.go
│   │   │   ├── recovery.go
│   │   │   └── lease.go
│   │   │
│   │   ├── collaboration/
│   │   │   ├── service.go
│   │   │   ├── objectives.go
│   │   │   ├── messages.go
│   │   │   ├── participants.go
│   │   │   ├── tasks.go
│   │   │   ├── wakes.go
│   │   │   └── runner.go
│   │   │
│   │   ├── workspace/
│   │   │   ├── service.go
│   │   │   ├── binding.go
│   │   │   ├── environment.go
│   │   │   ├── preflight.go
│   │   │   ├── snapshot.go
│   │   │   └── delivery.go
│   │   │
│   │   └── verification/
│   │       ├── service.go
│   │       ├── executor.go
│   │       └── evidence.go
│   │
│   ├── agent/
│   │   ├── agent.go
│   │   ├── harness.go
│   │   ├── model.go
│   │   ├── capabilities.go
│   │   ├── discovery.go
│   │   ├── events.go
│   │   ├── launch.go
│   │   ├── requests.go
│   │   ├── observe.go
│   │   ├── redact.go
│   │   ├── searchpath.go
│   │   │
│   │   ├── claude/
│   │   │   ├── claude.go
│   │   │   ├── session.go
│   │   │   └── telemetry.go
│   │   │
│   │   ├── codex/
│   │   │   ├── codex.go
│   │   │   ├── run.go
│   │   │   ├── models.go
│   │   │   ├── profile_lease.go
│   │   │   ├── profile_recovery.go
│   │   │   ├── profile_remove.go
│   │   │   ├── telemetry.go
│   │   │   ├── telemetry_config.go
│   │   │   └── telemetry_launch.go
│   │   │
│   │   ├── acp/
│   │   │   ├── client.go
│   │   │   ├── pool.go
│   │   │   ├── telemetry.go
│   │   │   └── codex_telemetry.go
│   │   │
│   │   └── mock/
│   │       ├── agent.go
│   │       ├── session.go
│   │       └── scenarios.go
│   │
│   ├── governance/
│   │   ├── service.go
│   │   ├── budget.go
│   │   ├── approval.go
│   │   └── policy.go
│   │
│   ├── integration/
│   │   ├── service.go
│   │   ├── connection.go
│   │   └── credentials.go
│   │
│   ├── models/
│   │   ├── project/
│   │   │   ├── project.go
│   │   │   ├── repository.go
│   │   │   └── configuration.go
│   │   │
│   │   ├── team/
│   │   │   ├── agent.go
│   │   │   ├── profile.go
│   │   │   ├── roles.go
│   │   │   └── enums.go
│   │   │
│   │   ├── knowledge/
│   │   │   ├── knowledge.go
│   │   │   ├── source.go
│   │   │   └── manifest.go
│   │   │
│   │   ├── working/
│   │   │   ├── objective.go
│   │   │   ├── issue.go
│   │   │   ├── comment.go
│   │   │   └── enums.go
│   │   │
│   │   ├── execution/
│   │   │   ├── execution.go
│   │   │   ├── attempt.go
│   │   │   ├── turn.go
│   │   │   ├── session.go
│   │   │   ├── review.go
│   │   │   ├── checkpoint.go
│   │   │   └── enums.go
│   │   │
│   │   ├── collaboration/
│   │   │   ├── objective.go
│   │   │   ├── message.go
│   │   │   ├── participant.go
│   │   │   ├── task.go
│   │   │   └── enums.go
│   │   │
│   │   ├── governance/
│   │   │   ├── budget.go
│   │   │   ├── approval.go
│   │   │   └── policy.go
│   │   │
│   │   ├── integration/
│   │   │   ├── connection.go
│   │   │   └── external_link.go
│   │   │
│   │   ├── observability/
│   │   │   ├── models.go
│   │   │   ├── enums.go
│   │   │   ├── evidence.go
│   │   │   └── read.go
│   │   │
│   │   ├── chat/
│   │   │   └── chat.go
│   │   │
│   │   └── discovery/
│   │       └── status.go
│   │
│   ├── handler/
│   │   ├── desktop/
│   │   │   ├── connection.go
│   │   │   ├── console.go
│   │   │   ├── project.go
│   │   │   ├── project_discovery.go
│   │   │   ├── team.go
│   │   │   ├── knowledge.go
│   │   │   ├── objectives.go
│   │   │   ├── issues.go
│   │   │   ├── issue_events.go
│   │   │   ├── session.go
│   │   │   ├── chat.go
│   │   │   ├── governance.go
│   │   │   ├── integration.go
│   │   │   └── observability.go
│   │   │
│   │   ├── mcp/
│   │   │   ├── server.go
│   │   │   └── objective_projection.go
│   │   │
│   │   └── otlp/
│   │       ├── ingestion.go
│   │       └── receiver.go
│   │
│   ├── external/
│   │   ├── git/
│   │   │   └── git.go
│   │   │
│   │   ├── github/
│   │   │   ├── client.go
│   │   │   ├── repository.go
│   │   │   ├── issue.go
│   │   │   ├── pull_request.go
│   │   │   └── checks.go
│   │   │
│   │   ├── jira/
│   │   │   ├── client.go
│   │   │   ├── project.go
│   │   │   └── issue.go
│   │   │
│   │   ├── workspace/
│   │   │   ├── workspace.go
│   │   │   ├── delivery.go
│   │   │   └── timeout.go
│   │   │
│   │   └── discovery/
│   │       ├── discovery.go
│   │       └── timeouts.go
│   │
│   ├── store/
│   │   ├── coordination.go
│   │   ├── execution.go
│   │   ├── events.go
│   │   │
│   │   ├── sqlite/
│   │   │   ├── storage.go
│   │   │   ├── working_projects.go
│   │   │   ├── working.go
│   │   │   ├── team.go
│   │   │   ├── roles.go
│   │   │   ├── global_knowledge.go
│   │   │   ├── knowledge_source.go
│   │   │   ├── harness_settings.go
│   │   │   ├── settings.go
│   │   │   ├── executions.go
│   │   │   ├── coordination.go
│   │   │   ├── coord_objectives.go
│   │   │   ├── coord_messages.go
│   │   │   ├── coord_participants.go
│   │   │   ├── coord_reviews.go
│   │   │   ├── coord_tasks.go
│   │   │   ├── coord_turns.go
│   │   │   ├── coord_wakes.go
│   │   │   ├── coord_insights.go
│   │   │   ├── events.go
│   │   │   ├── desktop.go
│   │   │   └── chat.go
│   │   │
│   │   ├── duckdb/
│   │   │   ├── store.go
│   │   │   ├── storage.go
│   │   │   ├── migrate.go
│   │   │   ├── validate.go
│   │   │   ├── agents.go
│   │   │   ├── evidence.go
│   │   │   ├── knowledge.go
│   │   │   ├── outcomes.go
│   │   │   ├── queries.go
│   │   │   ├── read.go
│   │   │   ├── snapshots.go
│   │   │   └── traces.go
│   │   │
│   │   └── memory/
│   │       ├── store.go
│   │       ├── agents.go
│   │       ├── collaboration.go
│   │       ├── executions.go
│   │       ├── issues.go
│   │       ├── knowledge.go
│   │       ├── projects.go
│   │       └── turns.go
│   │
│   └── pkg/
│       ├── buildinfo/
│       │   └── buildinfo.go
│       ├── erp/
│       │   └── errors.go
│       └── telemetry/
│           └── provider.go
│
├── tests/
├── go.mod
└── go.sum