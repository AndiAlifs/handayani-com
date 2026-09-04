/**
 * Formats an hours value for display in the active language.
 *
 * Indonesian writes decimals with a comma ("6,5 jam"), so the raw number
 * interpolation used previously read wrong to every student on the page.
 *
 * Uses the browser's Intl rather than Angular's `number` pipe on purpose: the
 * pipe needs registered locale data and a LOCALE_ID, and hardcoding LOCALE_ID
 * to 'id' would leave numbers and dates Indonesian even after a viewer switches
 * the app to English. This follows the active language instead, and costs
 * nothing in bundle size.
 */
export function formatHours(value: number | null | undefined, lang: string): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '';
  const locale = lang === 'en' ? 'en-US' : 'id-ID';
  return new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(value);
}
