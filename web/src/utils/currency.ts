export interface CurrencyConfig {
  currencyName?: string;
  currencyEmoji?: string;
  premiumEnabled?: boolean;
}

/**
 * Formats a point/currency number cleanly: rounds to 1 decimal place,
 * trims trailing `.0` for whole numbers, and adds thousands separators.
 */
export function formatNumber(amount: number): string {
  if (!Number.isFinite(amount)) return '0';
  const rounded = Math.round(amount * 10) / 10;
  if (rounded === 0) return '0';

  const neg = rounded < 0;
  const abs = Math.abs(rounded);
  const hasFrac = !Number.isInteger(abs);
  const formatted = abs.toLocaleString('en-US', {
    minimumFractionDigits: hasFrac ? 1 : 0,
    maximumFractionDigits: 1,
  });
  return neg ? `-${formatted}` : formatted;
}

/**
 * Formats a point amount using the server's custom Pro currency branding when active,
 * falling back to "<num> pts".
 */
export function formatCurrency(amount: number, guild?: CurrencyConfig | null): string {
  const numStr = formatNumber(amount);
  if (guild?.premiumEnabled) {
    const emoji = (guild.currencyEmoji || '').trim();
    const name = (guild.currencyName || '').trim();
    if (emoji || name) {
      return [emoji, numStr, name].filter(Boolean).join(' ');
    }
  }
  return `${numStr} pts`;
}

export function formatSignedCurrency(amount: number, guild?: CurrencyConfig | null): string {
  const rounded = Math.round(amount * 10) / 10;
  const formatted = formatCurrency(amount, guild);
  return rounded > 0 ? `+${formatted}` : formatted;
}
