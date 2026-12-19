// Labels for MCP and plugin discovery rows. The backend marks every row with
// where its state came from: "native" is what the harness CLI reported, "file"
// is a declaration read from a configuration file and proves only that
// something is configured.

export type CapabilityOrigin = "native" | "file" | string;

export function mcpStateLabel(server: { enabled: string; connection: string }): string {
 switch (server.connection) {
  case "connected": return "Connected";
  case "failed": return "Connection failed";
  case "needs authentication": return "Needs authentication";
  case "pending approval": return "Pending approval";
  case "disabled": return "Disabled";
 }
 return server.enabled === "enabled" ? "Enabled · connection not verified" : "Not verified";
}

export function pluginStateLabel(plugin: { enabled: string; origin: CapabilityOrigin }): string {
 const state = plugin.enabled === "enabled" ? "Enabled" : plugin.enabled === "disabled" ? "Disabled" : "";
 if (!state) return "Not verified";
 return plugin.origin === "file" ? state + " (config file)" : state;
}

export function inventoryNote(count: number, noun: "servers" | "plugins", items: { origin: CapabilityOrigin }[]): string {
 const native = items.some(item => item.origin === "native");
 if (noun === "servers") return `${count} ${native ? "servers · State from the native CLI" : "declared servers · Connection status unverified"}`;
 return `${count} ${native ? "installed plugins · State from the native CLI" : "installed declarations · Enabled state unverified"}`;
}
