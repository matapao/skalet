// What a part of the build adds to the launcher: sections of the settings, words to ask in Skalet's thread, and
// actions in an app's menu. The launcher goes through the parts its variant's entry gives it (full.ts, first.ts) and
// names none; a variant without a part has none of its code.
import type { AppView } from './apps.ts';

/** The settings the launcher shows (GET /api/settings): the name, the suggestions, and what the build's parts add. */
export type Status = {
  name: string;
  suggestions: { skalet: boolean; off: string[] };
  [field: string]: unknown;
};

/** What a section of the settings is drawn with: the settings now, the way to save a change, Skalet's version. */
type SettingsContext = {
  status: Status;
  save: (update: Record<string, unknown>) => Promise<Status>;
  version: string;
};

/** One action in an app's menu. */
type AppAction = { label: string; run: () => Promise<unknown>; kind?: string };

export type LauncherPart = {
  /** Its section in the settings, after Skalet's own; null where it has none here (as outside the desktop app). */
  settings?: (context: SettingsContext) => HTMLElement | null;
  /** Its section again, once a change was saved: the settings as they are now. */
  saved?: (status: Status) => void;
  /** What it offers to ask in Skalet's thread. */
  asks?: (status: Status) => string[];
  /** Its actions in an app's menu. */
  appActions?: (app: AppView) => AppAction[];
};
