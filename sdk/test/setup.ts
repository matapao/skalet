// Every test process of the SDK starts here (`node --test --import ./test/setup.ts`), so it gives the same answer on
// every machine and in every run: it runs in UTC, with fast-check's seed fixed (FC_SEED to rerun or explore).
import fc from 'fast-check';

process.env.TZ = 'UTC';
fc.configureGlobal({ seed: Number(process.env.FC_SEED ?? 2026) });
