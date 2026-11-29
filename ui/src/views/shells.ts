// The marks a shell writes, so a terminal knows where each command starts and ends, its exit code and its folder:
//   OSC 133;A  a prompt starts          OSC 133;B  the prompt ends: the person types from here
//   OSC 133;C  the command runs         OSC 133;D;<exit>  it ended, with its exit code
//   OSC 633;E;<command line>  the command as the shell read it (VS Code's escaping: \\ and \x3b)
//   OSC 7;file://<host><folder>  the folder
// These are the marks VS Code's shell integration and other terminals write. Each script loads the person's own startup
// files first, so the shell is theirs; then it adds the marks. bash and zsh get them; other shells run as they are,
// without marks (the screen is still there, but not the commands).
import fs from 'node:fs';
import path from 'node:path';

export type ShellSetup = { args: string[]; env: Record<string, string>; marks: boolean };

// The lines are kept apart from TypeScript's template literals, whose ${…} is the shell's too.
const BASH =
  [
    "# ui: the person's own startup files first; then the marks (OSC 133, 633;E, 7)",
    'if [ -n "$UI_LOGIN" ]; then',
    '  [ -f /etc/profile ] && . /etc/profile',
    '  for __ui_f in ~/.bash_profile ~/.bash_login ~/.profile; do [ -f "$__ui_f" ] && { . "$__ui_f"; break; }; done',
    'else',
    '  [ -f ~/.bashrc ] && . ~/.bashrc',
    'fi',
    'unset UI_LOGIN __ui_f',
    '__ui_esc() { local s="$1"; s="${s//\\\\/\\\\\\\\}"; s="${s//;/\\\\x3b}"; s="${s//$\'\\n\'/\\\\x0a}"; printf \'%s\' "$s"; }',
    '__ui_cmd() { local c; c=$(HISTTIMEFORMAT= builtin history 1 2>/dev/null); c="${c#"${c%%[![:space:]]*}"}"; c="${c#"${c%%[![:digit:]]*}"}"; c="${c#"${c%%[![:space:]]*}"}"; printf \'\\033]633;E;%s\\007\\033]133;C\\007\' "$(__ui_esc "$c")"; }',
    '__ui_prompt() { local s=$?; __ui_ready=; printf \'\\033]133;D;%s\\007\\033]7;file://%s%s\\007\\033]133;A\\007\' "$s" "${HOSTNAME:-localhost}" "$PWD"; return $s; }',
    'PROMPT_COMMAND="__ui_prompt${PROMPT_COMMAND:+; $PROMPT_COMMAND}"',
    'PS1="${PS1:-\\$ }\\[\\033]133;B\\007\\]"',
    'PS0=\'$(__ui_cmd)\'"${PS0}"',
    '# bash before 4.4 (macOS has 3.2) has no PS0: a command starts at the first DEBUG trap after a prompt',
    'if [ "${BASH_VERSINFO[0]}" -lt 4 ] || { [ "${BASH_VERSINFO[0]}" -eq 4 ] && [ "${BASH_VERSINFO[1]}" -lt 4 ]; }; then',
    '  __ui_ready=',
    '  __ui_debug() { [ -n "$__ui_ready" ] && [ -z "$COMP_LINE" ] || return 0; case "$BASH_COMMAND" in __ui_prompt*) return 0;; esac; __ui_ready=; __ui_cmd; }', // an empty line runs the prompt again: no command
    "  trap '__ui_debug' DEBUG",
    '  PROMPT_COMMAND="${PROMPT_COMMAND}; __ui_ready=1"',
    'fi',
  ].join('\n') + '\n';

const ZSHRC =
  [
    "# ui: the person's own .zshrc first; then the marks (OSC 133, 633;E, 7)",
    '__ui_dir="$ZDOTDIR"; ZDOTDIR="${UI_ZDOTDIR:-$HOME}"',
    '[ -f "$ZDOTDIR/.zshrc" ] && . "$ZDOTDIR/.zshrc"',
    '__ui_precmd() { local s=$?; if [ -n "$__ui_ran" ]; then printf \'\\033]133;D;%s\\007\' "$s"; fi; __ui_ran=; printf \'\\033]7;file://%s%s\\007\\033]133;A\\007\' "${HOST:-localhost}" "$PWD"; }',
    '__ui_preexec() { local c="$1"; c="${c//\\\\/\\\\\\\\}"; c="${c//;/\\\\x3b}"; c="${c//$\'\\n\'/\\\\x0a}"; __ui_ran=1; printf \'\\033]633;E;%s\\007\\033]133;C\\007\' "$c"; }',
    'autoload -Uz add-zsh-hook',
    'precmd_functions=(__ui_precmd ${precmd_functions[@]:#__ui_precmd})',
    'add-zsh-hook preexec __ui_preexec',
    'PS1="$PS1%{$(printf \'\\033]133;B\\007\')%}"',
  ].join('\n') + '\n';
// zsh reads its other startup files from ZDOTDIR too: each loads the person's own, keeps the ZDOTDIR that file set (an
// XDG setup sets it in ~/.zshenv), then points back here
const zshFile = (name: string) =>
  [
    `__ui_dir="$ZDOTDIR"; ZDOTDIR="\${UI_ZDOTDIR:-$HOME}"`,
    `[ -f "$ZDOTDIR/${name}" ] && . "$ZDOTDIR/${name}"`,
    'UI_ZDOTDIR="$ZDOTDIR"; ZDOTDIR="$__ui_dir"',
  ].join('\n') + '\n';

/** How to start this shell with the marks, writing its scripts into dir. */
export function shellSetup(
  shell: string,
  dir: string,
  o: { login?: boolean; env?: NodeJS.ProcessEnv } = {},
): ShellSetup {
  const base = path
    .basename(shell)
    .toLowerCase()
    .replace(/\.exe$/, '');
  const at = path.join(dir, 'shell');
  fs.mkdirSync(at, { recursive: true });
  if (base === 'bash') {
    const rc = path.join(at, 'bash-rc.sh');
    fs.writeFileSync(rc, BASH);
    return {
      args: ['--rcfile', rc, '-i'],
      env: { BASH_SILENCE_DEPRECATION_WARNING: '1', ...(o.login ? { UI_LOGIN: '1' } : {}) },
      marks: true,
    }; // macOS's bash says zsh is the default, unless silenced
  }
  if (base === 'zsh') {
    const z = path.join(at, 'zsh');
    fs.mkdirSync(z, { recursive: true });
    fs.writeFileSync(path.join(z, '.zshrc'), ZSHRC);
    for (const f of ['.zshenv', '.zprofile', '.zlogin']) fs.writeFileSync(path.join(z, f), zshFile(f));
    return {
      args: o.login ? ['-l', '-i'] : ['-i'],
      env: { ZDOTDIR: z, UI_ZDOTDIR: o.env?.ZDOTDIR ?? o.env?.HOME ?? '' },
      marks: true,
    };
  }
  return { args: [], env: {}, marks: false };
}

/** A command line as the shell sent it in OSC 633;E: \\ is a backslash, \xNN a byte. */
export const unescapeLine = (s: string) =>
  s.replace(/\\\\|\\x([0-9a-fA-F]{2})/g, (_m, h) => (h ? String.fromCharCode(parseInt(h, 16)) : '\\'));
