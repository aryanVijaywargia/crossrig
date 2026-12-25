import { useState } from 'react';
import { Link } from 'react-router-dom';
import type {
  CodingChangeTest,
  CodingChangeTestAnswer,
  CodingChangeTestResult,
  CodingChangeTestWork,
  CodingHelper,
  CodingSetupItem,
} from '../../../api/coding';
import { DateTime } from '../../../components/ui/DateTime';
import {
  Action,
  Code,
  Dot,
  LoadError,
  QUIET_ACTION,
  Sentence,
  TD,
  TEXT_LINK,
  TH,
  Waiting,
} from '../kit';
import { useCodingChangeTest, useDoChangeTest } from '../queries';
import { Command, PRICE } from '../skills/SkillTests';
import { testPriceOf, useHelper } from '../work/helper';
import { WorkingBox } from '../work/WorkingBox';
import { dayText, modelName, plural, sessionPath } from '../words';

const TONES: Record<CodingChangeTestAnswer['tone'], string> = {
  good: 'var(--ok)',
  bad: 'var(--alarm)',
  not_sure: 'var(--fg-3)',
};
const WORDS = { right: 'Right', wrong: 'Wrong', unclear: 'Not sure' } as const;

/** Below a line that Crossrig added: what a test of it showed, and the way to do one. */
export function TestChange({
  isLinked,
  item: { agent, id, name, no_test, test, test_runs = false },
}: {
  /** The person comes from "Test it", so it is open. */
  isLinked: boolean;
  item: CodingSetupItem;
}) {
  const [isOpen, setIsOpen] = useState(isLinked || test_runs);
  const action = test || test_runs ? (isOpen ? 'Hide the test' : 'Show the test') : 'Test it';
  if (no_test && !test) {
    return (
      <p className="m-0 mt-1 max-w-[76ch] text-xs leading-[1.5] text-fg-3">
        It can’t be tested. {no_test}
      </p>
    );
  }
  return (
    <div className="mt-1 max-w-[76ch]">
      <div className="flex flex-wrap items-baseline gap-x-6">
        {test ? (
          <span className="flex min-w-0 items-baseline gap-2 leading-[1.45]">
            <Dot color={TONES[test.tone]} />
            <span>
              {test.headline}.{' '}
              <span className="text-xs text-fg-3">
                Tested <DateTime relative value={test.finished_at} />
              </span>
            </span>
          </span>
        ) : null}
        {test_runs && !isOpen ? <span className="text-xs text-fg-3">A test runs now</span> : null}
        <button
          type="button"
          aria-expanded={isOpen}
          aria-label={`${action}: ${name}`}
          className={`-mx-2 ${QUIET_ACTION}`}
          onClick={() => setIsOpen(!isOpen)}
        >
          {action}
        </button>
      </div>
      {isOpen ? <Opened agent={agent} id={id} /> : null}
    </div>
  );
}

function Opened({ agent, id }: Pick<CodingSetupItem, 'agent' | 'id'>) {
  const { data, error, isError, refetch } = useCodingChangeTest(id);
  if (!data) {
    return isError ? (
      <LoadError
        title="Could not look for earlier tasks."
        error={error}
        onRetry={() => void refetch()}
      />
    ) : (
      <Waiting className="h-[120px]" />
    );
  }
  return (
    <div className="space-y-3 pb-2 pt-1 leading-[1.5]">
      {data.result ? <Result result={data.result} /> : null}
      {data.no_result ? (
        <p className="m-0 text-fg-2 [overflow-wrap:anywhere]">{data.no_result}</p>
      ) : null}
      {data.working ? (
        <Working id={id} test={data} work={data.working} />
      ) : data.command ? (
        <Start agent={agent} command={data.command} id={id} test={data} />
      ) : (
        <p className="m-0 text-fg-2">
          {data.result ? 'It can’t be tested again now.' : 'It can’t be tested.'} {data.why_not}
        </p>
      )}
    </div>
  );
}

/** The number of runs comes first, because it is what the test takes from the person. */
function Start({
  agent,
  command,
  id,
  test,
}: Pick<CodingSetupItem, 'agent' | 'id'> & { command: string; test: CodingChangeTest }) {
  const { model, most_runs = 0, paused_runs, price, requests, result, shows_problem, unseen } = test;
  const { usual_runs = 0 } = test;
  const { helper } = useHelper();
  const change = useDoChangeTest(id);
  // Crossrig can't ask Codex who is signed in. Its price says that it has to be signed in.
  const isCodex = agent === 'codex';
  const uses = isCodex
    ? model && price
    : helper?.state === 'ready' && helper.key_source !== 'crossrig' && testPriceOf(helper);
  const canStart = Boolean(uses);
  const what = shows_problem
    ? 'You see if the problem is gone, and if the tasks still work.'
    : unseen;
  return (
    <div>
      <p className="m-0 text-fg-2">
        <strong className="font-medium text-fg">
          {paused_runs === undefined
            ? `${plural(usual_runs, 'run')}, at most ${most_runs}${model ? `, with ${modelName(model)}` : ''}.`
            : `${plural(paused_runs, 'run')} of ${Math.max(usual_runs, paused_runs)} done, at most ${most_runs} in all${model ? `, with ${modelName(model)}` : ''}.`}
        </strong>{' '}
        {paused_runs !== undefined
          ? 'The test goes on where it stopped.'
          : result
            ? shows_problem
              ? ''
              : unseen
            : `${requests.length} earlier tasks are done again in copies of this project, with the line and without it. ${what}`}
        {canStart
          ? ` A run that breaks off is done again and not counted. ${uses}`
          : null}
      </p>
      {canStart ? (
        <>
          <div className="mt-2">
            <Action
              main={!result}
              busy={change.isPending}
              onClick={() =>
                change.mutate({
                  action: 'start',
                  most_runs,
                  shows_problem,
                  ...(result ? { again: true } : {}),
                })
              }
            >
              {change.isPending
                ? 'Starting…'
                : paused_runs === undefined
                  ? `${result ? 'Test it again' : 'Start the test'}: ${plural(usual_runs, 'run')}`
                  : 'Go on with the test'}
            </Action>
          </div>
          {change.isError ? <Problem text={change.error.message} /> : null}
        </>
      ) : (
        <InTerminal
          command={model ? command : `${command} --model MODEL`}
          helper={isCodex ? undefined : helper}
          noModel={!model}
        />
      )}
      <details className="mt-1.5 text-xs text-fg-3">
        <summary className="w-fit cursor-pointer max-md:py-1.5">
          How it works, and <span className={TEXT_LINK}>which tasks</span>
        </summary>
        <p className="m-0 mt-1">
          First it tries the check of each task in a closed copy, without a model. That can take
          some minutes. Another commit takes the place of a task that can’t pass there. Then the
          runs start. {canStart ? null : PRICE} The result shows up here.
        </p>
        <Tasks requests={requests} />
        {canStart ? (
          <>
            <p className="m-0 mt-2">In a terminal, you can also leave out a task:</p>
            <Command text={command} />
          </>
        ) : null}
      </details>
    </div>
  );
}

/** For when Crossrig can't start the agent itself. */
function InTerminal({
  command,
  helper,
  noModel,
}: {
  command: string;
  helper?: CodingHelper;
  noModel: boolean;
}) {
  return (
    <>
      <p className="m-0 mt-1 text-fg-2">
        {helper && helper.state !== 'missing' ? (
          <>
            To start it here, run <Code>claude</Code> in a terminal and sign in.{' '}
            {helper.key_source === 'crossrig'
              ? 'The API key in Crossrig is only for its repairs. '
              : null}
            Or start the test in a terminal:
          </>
        ) : noModel ? (
          'Crossrig can’t see which model your Codex uses. Start the test in a terminal, with the name of the model:'
        ) : (
          'Start it in a terminal:'
        )}
      </p>
      <Command text={command} />
    </>
  );
}

function Tasks({ requests }: Pick<CodingChangeTest, 'requests'>) {
  return (
    <ul className="m-0 mt-1 list-none p-0">
      {requests.map(({ at, commit, session_id, title }) => (
        <li key={session_id ?? commit}>
          {session_id ? (
            <Link to={sessionPath(session_id)} className={`${TEXT_LINK} max-md:py-1.5`}>
              Your first request of {dayText(new Date(at))}
            </Link>
          ) : (
            <>
              Commit {commit}: {title}
            </>
          )}
        </li>
      ))}
    </ul>
  );
}

function Working({
  id,
  test: { most_runs, price, requests, unseen, usual_runs = 0 },
  work: { phase, runs_done, runs_of, says, started_at },
}: {
  id: string;
  test: CodingChangeTest;
  work: CodingChangeTestWork;
}) {
  const { helper } = useHelper();
  const change = useDoChangeTest(id);
  const stop = () => change.mutate({ action: 'stop' });
  if (phase === 'asking') {
    return (
      <div role="status" className="rounded-[8px] border border-line bg-soft px-3 py-3">
        <p className="m-0 font-medium">These runs can say less than this page said before. Do you still want them?</p>
        <p className="m-0 mt-1 text-fg-2">
          {unseen} {plural(usual_runs, 'run')}, at most {most_runs}.{' '}
          {price ?? (helper ? testPriceOf(helper) : null)}
        </p>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Action busy={change.isPending} onClick={() => change.mutate({ action: 'go_on' })}>
            Start {plural(usual_runs, 'run')}
          </Action>
          <button type="button" className={QUIET_ACTION} onClick={stop}>
            Don’t test it
          </button>
        </div>
        {change.isError ? <Problem text={change.error.message} /> : null}
      </div>
    );
  }
  const isStopping = phase === 'stopping';
  const label = isStopping
    ? 'Stopping, and taking the copies away'
    : phase === 'checking'
      ? 'Trying the checks of the tasks. No run has started yet'
      : `${runs_done} of ${plural(runs_of, 'run')} done`;
  return (
    <>
      <WorkingBox
        error={change.error?.message}
        isStopping={isStopping || change.isPending}
        label={label}
        onStop={stop}
        startedAt={started_at}
      >
        {says && !isStopping ? (
          <p className="m-0 text-xs text-fg-2 [overflow-wrap:anywhere]">{says}</p>
        ) : null}
        <p className="m-0 text-xs text-fg-3">
          You can close this page. The test goes on as long as Crossrig runs, and a stop keeps the
          runs that are done.
        </p>
      </WorkingBox>
      <details className="text-xs text-fg-3">
        <summary className={`w-fit cursor-pointer max-md:py-1.5 ${TEXT_LINK}`}>Which tasks</summary>
        <Tasks requests={requests} />
      </details>
    </>
  );
}

function Problem({ text }: { text: string }) {
  return (
    <p role="alert" className="m-0 mt-2 text-xs text-err">
      {text}
    </p>
  );
}

function Result({
  result: { model, requests, right_means, runs, says },
}: {
  result: CodingChangeTestResult;
}) {
  return (
    <div>
      {says.map((line) => (
        <p key={line} className="m-0 text-fg-2">
          <Sentence>{line}</Sentence>
        </p>
      ))}
      <table className="mt-2 border-separate border-spacing-0">
        <thead>
          <tr>
            <th scope="col" className={TH}>
              Task
            </th>
            <th scope="col" className={TH}>
              Without the line
            </th>
            <th scope="col" className={TH}>
              With it
            </th>
          </tr>
        </thead>
        <tbody>
          {requests.map(({ at, commit, session_id, with: withLine, without }) => (
            <tr key={session_id ?? commit}>
              <td className={TD}>
                {session_id ? (
                  <Link to={sessionPath(session_id)} className={TEXT_LINK}>
                    Request of {dayText(new Date(at))}
                  </Link>
                ) : (
                  `Commit ${commit}`
                )}
              </td>
              <td className={TD}>{WORDS[without]}</td>
              <td className={TD}>{WORDS[withLine]}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className="m-0 mt-2 text-xs text-fg-3">
        {right_means} {plural(runs, 'run')} with {modelName(model)}.
      </p>
    </div>
  );
}
