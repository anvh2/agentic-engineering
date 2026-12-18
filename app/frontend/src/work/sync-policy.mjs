export function trackerCategory(status, provider) {
  if (status === "DONE") return "DONE";
  if (provider === "GitHub" || status === "BACKLOG" || status === "TODO") return "TODO";
  return "IN_PROGRESS";
}

export function compareTracker(local, remote, provider) {
  const category = trackerCategory(local.status, provider);
  const title = local.title !== remote.title;
  const body = local.description !== remote.description;
  return {
    title, body, text: title || body,
    protectedBody: body && Boolean(remote.richText),
    status: remote.category !== category,
    reopen: remote.category === "TODO" && local.status === "DONE",
    close: remote.category === "DONE" && local.status !== "DONE",
    target: provider === "GitHub" ? (category === "DONE" ? "closed" : "open") : category,
    transitions: (remote.transitions ?? []).filter(t => t.category === category)
  };
}
