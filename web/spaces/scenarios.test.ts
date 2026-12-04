// The contract scenarios, test/scenarios/*.json, through the Spaces client (testing/scenarios.ts): each marked
// "browser" against the Go kernel, as an app's page reaches it, and each marked "solo" against the page's local space.
import { test } from '../testing/runner.ts';
import { run, scenarios } from './testing/scenarios.ts';

for (const s of await scenarios()) {
  for (const where of ['browser', 'solo'] as const) {
    if (s.runners.includes(where)) test(where + ': ' + s.name + ': ' + s.about, () => run(s, where));
  }
}
