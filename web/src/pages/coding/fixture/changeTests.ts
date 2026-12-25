/** Made-up tests of an added line: some seconds for the checks, then eight runs and a result. */

import type {
  CodingChangeTest,
  CodingChangeTestResult,
  CodingSetupItem,
} from '../../../api/coding';

interface Started {
  at: number;
  takesMs: number;
  /** How many runs were done at the stop. */
  stopped?: number;
}

const RUNS = 8;
const SAYS = [
  'Copying your project as it was before each of 4 tasks.',
  'Getting the packages that the project needs. This can take a minute.',
  'Try 3 of at most 12, 4be1c07d: its check passed, in 12s.',
];

export class SampleChangeTests {
  private readonly started = new Map<string, Started>();

  start(change: string, takesMs: number) {
    const before = this.started.get(change)?.stopped ?? 0;
    // It goes on where it was.
    const at = Date.now() - (before > 0 ? this.partOf(before) * takesMs : 0);
    this.started.set(change, { at, takesMs });
  }

  stop(change: string) {
    const one = this.started.get(change);
    if (one) one.stopped = this.doneOf(one);
  }

  /** The first third of the time is for the checks. */
  private partOf(runs: number) {
    return 1 / 3 + (runs / RUNS) * (2 / 3);
  }

  private share({ at, takesMs }: Started) {
    return takesMs > 0 ? Math.min(1, (Date.now() - at) / takesMs) : 1;
  }

  private doneOf(one: Started) {
    return Math.max(0, Math.floor(((this.share(one) - 1 / 3) / (2 / 3)) * RUNS));
  }

  look(change: string, test: CodingChangeTest): CodingChangeTest {
    const one = this.started.get(change);
    if (!one) return test;
    if (one.stopped !== undefined) {
      return one.stopped > 0 ? { ...test, paused_runs: one.stopped } : test;
    }
    const share = this.share(one);
    if (share >= 1) return { ...test, result: resultOf(one, test) };
    const isChecking = share < 1 / 3;
    return {
      ...test,
      command: undefined,
      working: {
        phase: isChecking ? 'checking' : 'running',
        started_at: new Date(one.at).toISOString(),
        says: isChecking ? SAYS[Math.floor(share * 3 * SAYS.length)] : undefined,
        runs_done: this.doneOf(one),
        runs_of: isChecking ? 0 : RUNS,
      },
    };
  }

  mark(item: CodingSetupItem): CodingSetupItem {
    const one = this.started.get(item.id);
    if (!one || one.stopped !== undefined) return item;
    return this.share(one) < 1 ? { ...item, test_runs: true } : { ...item, test: answerOf(one) };
  }
}

const answerOf = ({ at, takesMs }: Started) =>
  ({
    headline: 'The line works: the problem was gone, and the earlier tasks still work',
    tone: 'good',
    finished_at: new Date(at + takesMs).toISOString(),
  }) as const;

const resultOf = (
  one: Started,
  { model = '', requests }: CodingChangeTest
): CodingChangeTestResult => ({
  answer: answerOf(one),
  says: [
    'The problem came up in 4 of 4 tasks without the line, and in 0 with it.',
    '4 of 4 tasks came out right both with the line and without it.',
  ],
  right_means:
    `Right means: ${model.startsWith('gpt') ? 'Codex' : 'Claude Code'} came to its end, changed files, and the check of the task passes with its work. That shows that the work broke nothing which the check sees. Whether the result is what you wanted, nobody looked at.`,
  model,
  runs: RUNS,
  requests: requests.map(({ at, commit, session_id }) => ({
    at,
    commit,
    session_id,
    without: 'right',
    with: 'right',
  })),
});
