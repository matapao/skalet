// The first variant's launcher, which people use first: Claude Code, Codex and the suggestions, and no part beyond.
import { showError } from '../shared/dom.ts';
import { start } from './main.ts';

start([]).catch(showError);
