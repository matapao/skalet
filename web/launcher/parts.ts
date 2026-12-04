// What a part of the build adds to the launcher: sections of the settings, words to ask in Skalet's thread, and
// actions in an app's menu. The launcher goes through the parts its variant's entry gives it (full.ts, first.ts) and
// names none; a variant without a part has none of its code.
import type { AppAction, AppView } from './apps.ts';

/** The settings the launcher shows (GET /api/settings): the name, the suggestions, and what the build's parts add. */
export type Status = {
  name: string;
  suggestions: { skalet: boolean; off: string[] };
  [field: string]: unknown;
};

export type LauncherPart = {
  settings?: (panel: ParentNode, save: (update: Record<string, unknown>) => Promise<Status>) => void;
  /** What it offers to ask in Skalet's thread. */
  asks?: (status: Status) => string[];
  /** Its actions in an app's menu. */
  appActions?: (app: AppView) => AppAction[];
};
