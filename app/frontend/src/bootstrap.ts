// Startup of the desktop UI. The backend opens its store asynchronously, so
// the first calls can answer "not ready" for a while. Startup must end in the
// application or in an explicit, retryable error, never in an empty window.

export const startupDeadlineMs = 30_000;
const retryDelayMs = 125;
const notReady = "desktop is not ready";

export class StartupTimeout extends Error {
  constructor(readonly deadlineMs: number) {
    super(`The backend did not answer within ${Math.round(deadlineMs / 1000)} seconds.`);
    this.name = "StartupTimeout";
  }
}

// openWithin runs open until it succeeds, retrying while the backend reports
// that it is not ready. It rejects with the backend's error as soon as that
// error is not a readiness one, and with StartupTimeout when the deadline
// passes, including when a single call never answers.
export async function openWithin(open: () => Promise<void>, deadlineMs = startupDeadlineMs, delayMs = retryDelayMs): Promise<void> {
  const started = Date.now();
  for (;;) {
    const remaining = deadlineMs - (Date.now() - started);
    if (remaining <= 0) throw new StartupTimeout(deadlineMs);
    try {
      await within(open(), remaining, deadlineMs);
      return;
    } catch (error) {
      if (error instanceof StartupTimeout || !String(error).includes(notReady)) throw error;
      await new Promise(resolve => setTimeout(resolve, delayMs));
    }
  }
}

function within(work: Promise<void>, remaining: number, deadlineMs: number): Promise<void> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const expired = new Promise<never>((_, reject) => { timer = setTimeout(() => reject(new StartupTimeout(deadlineMs)), remaining); });
  return Promise.race([work, expired]).finally(() => clearTimeout(timer));
}

export function describeStartupFailure(error: unknown): string {
  if (error instanceof StartupTimeout) return `${error.message} The runtime may still be opening its store or may be stuck. Retry, or restart the application and inspect its diagnostics.`;
  const text = String(error instanceof Error ? error.message : error).replace(/^Error:\s*/, "");
  if (text.includes(notReady)) return "The backend is still not ready. Retry in a moment.";
  return text;
}

export type StartupStatus = { phase: "starting" } | { phase: "failed"; message: string; retry: () => void };

export function renderStartup(root: HTMLElement, status: StartupStatus): void {
  root.replaceChildren();
  const panel = document.createElement("div");
  panel.className = "startup";
  panel.setAttribute("role", status.phase === "failed" ? "alert" : "status");
  const heading = document.createElement("h1");
  heading.textContent = status.phase === "failed" ? "Antra could not start" : "Starting Antra…";
  panel.append(heading);
  if (status.phase === "failed") {
    const detail = document.createElement("p");
    detail.textContent = status.message;
    const retry = document.createElement("button");
    retry.type = "button";
    retry.textContent = "Retry";
    retry.addEventListener("click", status.retry);
    panel.append(detail, retry);
  }
  root.append(panel);
}
