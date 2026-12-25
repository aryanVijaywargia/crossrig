import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useState } from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';
import { shouldRetryQuery } from './api/client';
import { AccessTokenGate } from './components/AccessTokenGate';
import { ThemeProvider } from './hooks/ThemeProvider';
import { codingRoutes } from './pages/coding/codingRoutes';
import { PATHS } from './pages/coding/words';

function createQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: shouldRetryQuery } },
  });
}

export function App() {
  const [queryClient] = useState(createQueryClient);

  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <BrowserRouter>
          <AccessTokenGate>
            <Routes>
              <Route path="/" element={<Navigate to={PATHS.home} replace />} />
              {codingRoutes}
            </Routes>
          </AccessTokenGate>
        </BrowserRouter>
      </ThemeProvider>
    </QueryClientProvider>
  );
}
