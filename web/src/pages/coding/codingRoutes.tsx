import { Navigate, Route } from 'react-router-dom';
import { CodingSessionsPage } from './CodingSessionsPage';
import { ConnectPage } from './connect/ConnectPage';
import { EvalsPage } from './evals/EvalsPage';
import { DraftPage } from './findings/DraftPage';
import { FindingPage } from './findings/FindingPage';
import { CodingFrame } from './frame/CodingFrame';
import { HomePage } from './home/HomePage';
import { NotHere } from './NotHere';
import { OneSetupPage } from './oneSetup/OneSetupPage';
import { CodingSessionPage } from './session/CodingSessionPage';
import { CodingSettingsPage } from './settings/CodingSettingsPage';
import { SkillsPage } from './skills/SkillsPage';
import { SuggestionsPage } from './suggestions/SuggestionsPage';
import { ToolsPage } from './tools/ToolsPage';
import { PATHS } from './words';

/** The pages. All but the first visit share one frame. */
export const codingRoutes = (
  <Route element={<CodingFrame />}>
    <Route path="/agents" element={<HomePage />} />
    <Route path="/agents/sessions" element={<CodingSessionsPage />} />
    <Route path="/agents/sessions/:id" element={<CodingSessionPage />} />
    <Route path="/agents/skills/:name?" element={<SkillsPage />} />
    <Route path="/agents/tools" element={<ToolsPage />} />
    <Route path="/agents/evals" element={<EvalsPage />} />
    <Route path="/agents/suggestions" element={<SuggestionsPage />} />
    <Route path="/agents/suggestions/done" element={<SuggestionsPage />} />
    <Route path="/agents/suggestions/:id" element={<FindingPage />} />
    <Route path="/agents/suggestions/:id/skill" element={<DraftPage kind="skill" />} />
    <Route path="/agents/suggestions/:id/eval" element={<DraftPage kind="eval" />} />
    <Route path="/agents/one-setup/:project" element={<OneSetupPage />} />
    <Route path="/agents/clean-up" element={<Navigate replace to={PATHS.switchOff} />} />
    <Route path="/agents/changes" element={<Navigate replace to={PATHS.done} />} />
    <Route path="/agents/connect" element={<ConnectPage />} />
    <Route path="/agents/settings" element={<CodingSettingsPage />} />
    <Route
      path="*"
      element={
        <NotHere title="Page not found" linkLabel="Home" linkTo={PATHS.home}>
          Crossrig has no page at this address.
        </NotHere>
      }
    />
  </Route>
);
