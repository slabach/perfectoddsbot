export const MIN_PARLAY_LEGS = 2;
export const MAX_PARLAY_LEGS = 8;

export function americanToDecimal(odds: number): number {
  if (!odds) return 1.0;
  if (odds > 0) {
    return odds / 100.0 + 1.0;
  }
  return 100.0 / -odds + 1.0;
}

export function calculateParlayMultiplier(oddsList: number[]): number {
  if (oddsList.length === 0) return 1.0;
  return oddsList.reduce((acc, o) => acc * americanToDecimal(o), 1.0);
}

export function multiplierToAmerican(multiplier: number): number {
  if (multiplier <= 1.0) return 0;
  if (multiplier >= 2.0) {
    return Math.round((multiplier - 1.0) * 100.0);
  }
  return -Math.round(100.0 / (multiplier - 1.0));
}

export function formatAmericanOdds(odds: number): string {
  if (odds > 0) return `+${odds}`;
  return `${odds}`;
}

export function formatParlayOdds(multiplier: number): string {
  const american = multiplierToAmerican(multiplier);
  if (american > 0) {
    return `+${american} (${multiplier.toFixed(2)}x)`;
  }
  if (american < 0) {
    return `${american} (${multiplier.toFixed(2)}x)`;
  }
  return `${multiplier.toFixed(2)}x`;
}

export function calculateSinglePayout(amount: number, odds: number): number {
  if (!Number.isFinite(amount) || amount <= 0 || !odds) return 0;
  if (odds > 0) {
    return amount + Math.trunc((amount * odds) / 100);
  }
  return amount + Math.trunc((amount * 100) / -odds);
}

export function calculateParlayPayout(amount: number, multiplier: number): number {
  if (!Number.isFinite(amount) || amount <= 0) return 0;
  return amount * multiplier;
}
