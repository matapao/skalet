// The full variant's launcher: every part of the build, main's own set, for people to build and try.
import { showError } from '../shared/dom.ts';
import { start } from './main.ts';
import { about } from './parts/about.ts';
import { another } from './parts/another.ts';
import { inference } from './parts/inference.ts';
import { network } from './parts/network.ts';

start([network(), inference(), another(), about()]).catch(showError);
