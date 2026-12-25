/**
 * Formatting utilities.
 */

const MINUTE_SECONDS = 60;
const HOUR_SECONDS = 3600;
const DAY_SECONDS = 86_400;

function pad2(value: number): string {
  return String(value).padStart(2, '0');
}

/**
 * Format a duration in milliseconds: "212ms", "14.21s", "2m 08s",
 * "2h 14m", "6d 0h 17m".
 */
export function formatDuration(ms: number | undefined | null): string {
  if (ms == null || !Number.isFinite(ms) || ms < 0) return '—';
  if (Math.round(ms) < 1000) return `${Math.round(ms)}ms`;
  const hundredths = Math.round(ms / 10);
  if (hundredths < 6000) return `${(hundredths / 100).toFixed(2)}s`;
  const totalSeconds = Math.round(ms / 1000);
  if (totalSeconds < HOUR_SECONDS) {
    return `${Math.floor(totalSeconds / MINUTE_SECONDS)}m ${pad2(totalSeconds % MINUTE_SECONDS)}s`;
  }
  const totalMinutes = Math.floor(totalSeconds / MINUTE_SECONDS);
  const minutes = pad2(totalMinutes % 60);
  if (totalSeconds < DAY_SECONDS) {
    return `${Math.floor(totalMinutes / 60)}h ${minutes}m`;
  }
  const days = Math.floor(totalMinutes / 1440);
  const hours = Math.floor((totalMinutes % 1440) / 60);
  return `${days}d ${hours}h ${minutes}m`;
}

/**
 * Format a token count with K/M suffix.
 */
export function formatTokens(count: number | undefined | null): string {
  if (count === undefined || count === null) return '-';
  if (count < 1000) return count.toString();
  if (count < 1000000) return `${(count / 1000).toFixed(1)}K`;
  return `${(count / 1000000).toFixed(1)}M`;
}

/**
 * Format a byte count using binary units.
 */
export function formatBytes(bytes: number | undefined | null): string {
  if (bytes === undefined || bytes === null) return '-';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 ** 3) return `${(bytes / 1024 ** 2).toFixed(1)} MB`;
  return `${(bytes / 1024 ** 3).toFixed(1)} GB`;
}

function parseDate(value: string | Date | undefined | null): Date | null {
  if (!value) return null;
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

function startOfLocalDay(date: Date): number {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
}

function formatCalendarDay(date: Date, now: Date): string {
  return date.toLocaleDateString('en-US', {
    month: 'short',
    day: 'numeric',
    year: date.getFullYear() === now.getFullYear() ? undefined : 'numeric',
  });
}

/**
 * The one local date-time format for timestamps: "Today 14:02:11",
 * "Yesterday 09:12:40", "Dec 8 14:02:11", "Dec 8, 2025 14:02:11".
 * Pair it with formatTimestamp for the UTC ISO value in a title tooltip
 * (components/ui/DateTime does both).
 */
export function formatDateTime(
  value: string | Date | undefined | null,
  now: Date = new Date()
): string {
  const date = parseDate(value);
  if (!date) return '—';
  const time = date.toLocaleTimeString('en-US', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  });
  const dayOffset = Math.round((startOfLocalDay(now) - startOfLocalDay(date)) / 86_400_000);
  const day =
    dayOffset === 0
      ? 'Today'
      : dayOffset === 1
        ? 'Yesterday'
        : dayOffset === -1
          ? 'Tomorrow'
          : formatCalendarDay(date, now);
  return `${day} ${time}`;
}

/**
 * Format a time relative to now: "just now", "42s ago", "3m ago", "5h ago",
 * "6d ago", "in 18h". Older than a week shows the calendar day.
 */
export function formatRelativeTime(
  value: string | Date | undefined | null,
  now: Date = new Date()
): string {
  const date = parseDate(value);
  if (!date) return '—';
  const diffSec = Math.round((now.getTime() - date.getTime()) / 1000);
  const absSec = Math.abs(diffSec);
  if (absSec < 5) return 'just now';
  if (absSec >= 7 * DAY_SECONDS) return formatCalendarDay(date, now);
  const amount =
    absSec < MINUTE_SECONDS
      ? `${absSec}s`
      : absSec < HOUR_SECONDS
        ? `${Math.floor(absSec / MINUTE_SECONDS)}m`
        : absSec < DAY_SECONDS
          ? `${Math.floor(absSec / HOUR_SECONDS)}h`
          : `${Math.floor(absSec / DAY_SECONDS)}d`;
  return diffSec > 0 ? `${amount} ago` : `in ${amount}`;
}

/**
 * Format a timestamp as its UTC ISO string, for title tooltips and exports.
 */
export function formatTimestamp(dateStr: string | undefined | null): string {
  const date = parseDate(dateStr);
  return date ? date.toISOString() : '—';
}
