const pt = (options) => new Intl.DateTimeFormat('pt-BR', options);
const clock = pt({ hour: '2-digit', minute: '2-digit' });
const dayMonth = pt({ day: 'numeric', month: 'short' });
const weekday = pt({ weekday: 'long', day: 'numeric', month: 'long' });
const numbers = [0, 1].map((digits) => new Intl.NumberFormat('pt-BR', { minimumFractionDigits: digits, maximumFractionDigits: digits }));

export const LIGHT_SCALE = 4095; // what the light sensor reads at its brightest

// What the panel shows of the readings, in reading order.
export const METRICS = {
  soil_pct: { name: 'Solo', long: 'Umidade do solo', unit: '%', digits: 0, min: 'min_soil_pct', max: 'max_soil_pct', domain: [0, 100] },
  air_rh_pct: { name: 'Ar', long: 'Umidade do ar', unit: '%', digits: 0, min: 'min_air_rh', max: 'max_air_rh', domain: [0, 100] },
  air_temp_c: { name: 'Temperatura', long: 'Temperatura do ar', unit: ' °C', digits: 1, min: 'min_air_temp_c', max: 'max_air_temp_c' },
  light_raw: { name: 'Luz', long: 'Luz', unit: '%', digits: 0, domain: [0, 100], scale: 100 / LIGHT_SCALE },
};

export const shown = (metric, value) => value * (METRICS[metric].scale ?? 1);

export function amount(metric, value) {
  if (value === undefined || value === null) return 'sem leitura';
  const { unit, digits } = METRICS[metric];
  return numbers[digits].format(shown(metric, value)) + unit;
}

export function limits(metric, profile) {
  const { min, max } = METRICS[metric];
  return min && profile ? { min: profile[min], max: profile[max] } : null;
}

// 'low', 'high' or '' for a value against the profile of the plant.
export function off(metric, value, profile) {
  const range = limits(metric, profile);
  if (!range || value === undefined || value === null) return '';
  return value < range.min ? 'low' : value > range.max ? 'high' : '';
}

export const time = (date) => clock.format(date);

const midnight = (date) => new Date(date.getFullYear(), date.getMonth(), date.getDate());
export const dayKey = (date) => midnight(date).getTime();

function daysAgo(date, now = new Date()) {
  return Math.round((midnight(now) - midnight(date)) / 86_400_000);
}

export function day(date) {
  const ago = daysAgo(date);
  if (ago === 0) return 'Hoje';
  if (ago === 1) return 'Ontem';
  const text = weekday.format(date);
  return text[0].toUpperCase() + text.slice(1);
}

export const shortDay = (date) => dayMonth.format(date).replace('.', '');

// "14:20", "ontem, 14:20" or "26 de dez, 14:20".
export function when(date) {
  const ago = daysAgo(date);
  if (ago === 0) return time(date);
  return `${ago === 1 ? 'ontem' : shortDay(date)}, ${time(date)}`;
}

const today = (date) => daysAgo(date) === 0;
export const since = (date) => (today(date) ? `desde as ${time(date)}` : `desde ${when(date)}`);
export const from = (date) => (today(date) ? `das ${time(date)}` : `de ${when(date)}`);
