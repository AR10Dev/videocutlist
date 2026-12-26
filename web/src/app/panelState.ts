export type WorkspaceTask = "cuts" | "detection" | "export";

export type WorkspacePanelState = {
  activeTask: WorkspaceTask;
  mediaOpen: boolean;
  tasksOpen: boolean;
  settingsOpen: boolean;
  projectToolsOpen: boolean;
  shortcutHelpOpen: boolean;
};

export const defaultWorkspacePanelState: WorkspacePanelState = {
  activeTask: "cuts",
  mediaOpen: true,
  tasksOpen: true,
  settingsOpen: false,
  projectToolsOpen: false,
  shortcutHelpOpen: false,
};
