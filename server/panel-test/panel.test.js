// Drives the panel in a real browser against the simulated greenhouse.
//
//   go build -C ../core -o /tmp/greenhouse-demo ./cmd/demo
//   DEMO=/tmp/greenhouse-demo npm test
//
// CHROME points to a browser when there is no installed Chrome.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdirSync } from 'node:fs';
import { after, before, describe, test } from 'node:test';
import { chromium } from 'playwright-core';

const { DEMO, CHROME, SHOTS } = process.env;
const zone = { TZ: 'America/Sao_Paulo' };
const sizes = { phone: { width: 390, height: 844 }, split: { width: 650, height: 900 }, desktop: { width: 1440, height: 900 } };
if (SHOTS) mkdirSync(SHOTS, { recursive: true });

let browser;
let port = 8190;
before(async () => {
  assert.ok(DEMO, 'set DEMO to the built cmd/demo');
  browser = await chromium.launch(CHROME ? { executablePath: CHROME, args: ['--no-sandbox'] } : { channel: 'chrome' });
});
after(() => browser?.close());

// greenhouse starts a demo of its own, so no test sees the answers of another.
async function greenhouse(scenario, at = ++port) {
  const demo = spawn(DEMO, ['-scenario', scenario, '-addr', `127.0.0.1:${at}`, '-every', '1s'], { env: { ...process.env, ...zone } });
  await new Promise((resolve, reject) => {
    demo.stdout.on('data', (text) => String(text).includes('simulated') && resolve());
    demo.stderr.on('data', (text) => reject(new Error(String(text))));
    demo.on('exit', (code) => reject(new Error(`demo ended with ${code}`)));
  });
  const stop = () => new Promise((resolve) => { demo.once('exit', resolve); demo.kill('SIGINT'); });
  return { url: `http://127.0.0.1:${at}`, at, stop };
}

async function open(t, url, viewport, more = {}) {
  const context = await browser.newContext({ viewport, locale: 'pt-BR', timezoneId: zone.TZ, reducedMotion: 'reduce', ...more });
  context.setDefaultTimeout(10_000);
  t.after(() => context.close());
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('console', (m) => /Content Security Policy/.test(m.text()) && errors.push(m.text()));
  t.after(() => assert.deepEqual(errors, []));
  await page.goto(url);
  return { context, page };
}

const shot = (page, name) => (SHOTS ? page.screenshot({ path: `${SHOTS}/${name}.png` }) : null);

async function fits(page) {
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
  assert.ok(wide <= 0, `${page.url()} is ${wide}px wider than the screen`);
  const small = await page.evaluate(() => [...document.querySelectorAll('button, select, .tabs a, .tag, .button')]
    .filter((el) => el.getClientRects().length)
    .map((el) => [el.textContent.trim().slice(0, 30), el.getBoundingClientRect()])
    .filter(([, box]) => box.height < 44 || box.width < 44).map(([text]) => text));
  assert.deepEqual(small, [], 'too small for a thumb');
}

for (const [name, viewport] of Object.entries(sizes)) {
  test(`the whole visit, ${name}`, async (t) => {
    const demo = await greenhouse('thirsty');
    t.after(demo.stop);
    const { page } = await open(t, demo.url, viewport, { hasTouch: name === 'phone' });

    // Readings, with the one out of place saying so.
    await page.getByRole('heading', { level: 1, name: 'A planta está com sede' }).waitFor();
    const soil = page.getByRole('link', { name: /^Umidade do solo: 2\d%, mínimo 30/ });
    await soil.waitFor();
    await page.getByRole('link', { name: /^Umidade do ar: \d+%/ }).waitFor();
    await page.getByRole('link', { name: /^Temperatura do ar: \d+,\d °C/ }).waitFor();
    await page.getByRole('link', { name: /^Luz: \d+%/ }).waitFor();
    await fits(page);
    await page.locator('.last img').evaluate((img) => img.decode());
    await shot(page, `${name}-now`);

    // The note is in sight without scrolling.
    const done = page.getByRole('button', { name: 'Feito' });
    const box = await done.boundingBox();
    assert.ok(box.y + box.height < viewport.height - (name === 'phone' ? 60 : 0), 'the answer is below the fold');

    // The screen changes only after the core answered.
    let release;
    const held = new Promise((resolve) => { release = resolve; });
    await page.route('**/done', async (route) => { await held; await route.continue(); });
    await done.click();
    await page.getByText('Enviando').waitFor();
    assert.ok(await done.isDisabled());
    assert.ok(await page.getByRole('heading', { level: 1, name: 'A planta está com sede' }).isVisible());
    release();
    await page.getByText(/^Feito, \d\d:\d\d$/).waitFor();
    // The watered pot arrives by itself, through the event stream.
    await page.getByRole('link', { name: /^Umidade do solo: 6\d%\./ }).waitFor();
    await page.getByRole('heading', { level: 1, name: 'Está tudo bem com a planta' }).waitFor();
    await shot(page, `${name}-answered`);

    // The past.
    await page.getByRole('link', { name: 'Histórico', exact: true }).click();
    await page.locator('.figure .line').nth(3).waitFor();
    assert.equal(await page.locator('.figure .band').count(), 3);
    await fits(page);
    await shot(page, `${name}-history`);
    for (const range of ['7 dias', '30 dias', 'Tudo']) {
      const loaded = page.waitForResponse((r) => r.url().includes('light_raw'));
      await page.getByRole('button', { name: range }).click();
      await loaded;
      await page.locator('.figures:not([aria-busy])').waitFor();
      assert.equal(await page.getByRole('button', { name: range }).getAttribute('aria-pressed'), 'true');
      assert.ok(await page.locator('.figure .line').first().getAttribute('d'));
    }
    assert.ok(await page.locator('.figure-soil_pct .mark').count() > 3, 'old requests are marked');
    await shot(page, `${name}-history-all`);
    const slider = page.getByRole('slider', { name: 'Umidade do solo no tempo' });
    await slider.focus();
    await page.keyboard.press('Home');
    assert.match(await slider.getAttribute('aria-valuetext'), /^\d+%, \d+ de \w+/);
    await page.locator('.figure-air_temp_c .readout b').waitFor();

    // A photo, and what the sensors read then.
    await page.getByRole('link', { name: 'Fotos', exact: true }).click();
    await page.locator('.strip .shot').nth(6).waitFor();
    await fits(page);
    await page.locator('.strip img').nth(6).evaluate((img) => img.decode());
    await shot(page, `${name}-photos`);
    await page.locator('.strip .shot').nth(6).click();
    await page.getByText('Naquela hora').waitFor();
    await page.locator('.facts dd').filter({ hasText: '°C' }).waitFor();
    await page.locator('.big img').evaluate((img) => img.decode());
    await fits(page);
    await shot(page, `${name}-photo`);
    const first = await page.getByRole('heading', { level: 1 }).textContent();
    await page.getByRole('link', { name: 'Anterior' }).click();
    await page.waitForFunction((old) => !['Foto', old].includes(document.querySelector('h1').textContent), first);
    await page.keyboard.press('ArrowRight');
    await page.waitForFunction((old) => document.querySelector('h1').textContent === old, first);
    await page.goBack();
    await page.getByRole('heading', { level: 1, name: 'Fotos' }).waitFor();
  });
}

test('opens with the core gone, and refuses to answer', async (t) => {
  const demo = await greenhouse('thirsty');
  const { page, context } = await open(t, demo.url, sizes.phone);
  await page.getByRole('button', { name: 'Feito' }).waitFor();
  await page.evaluate(() => navigator.serviceWorker.ready);
  await page.waitForFunction(() => navigator.serviceWorker.controller);
  await page.getByRole('link', { name: 'Histórico', exact: true }).click();
  await page.locator('.figure .line').nth(3).waitFor();
  await page.getByRole('link', { name: 'Agora', exact: true }).click();
  const opened = page.waitForResponse((r) => /photos\/\d+$/.test(r.url()));
  await page.reload();
  await opened;
  await page.getByRole('button', { name: 'Feito' }).waitFor();

  await demo.stop();
  await page.getByText(/^Sem conexão\. Dados das \d\d:\d\d$/).waitFor();
  assert.ok(await page.getByRole('button', { name: 'Feito' }).isDisabled());

  const sent = [];
  context.on('request', (r) => r.method() !== 'GET' && sent.push(r.url()));
  await page.reload();
  await page.getByRole('heading', { level: 1, name: 'A planta está com sede' }).waitFor();
  await page.getByText(/^Sem conexão\. Dados das/).waitFor();
  await page.getByRole('link', { name: /^Umidade do solo: 2\d%/ }).waitFor();
  assert.ok(await page.getByRole('button', { name: 'Feito' }).isDisabled());
  await page.getByText('Dá para responder quando ela voltar').waitFor();
  await page.locator('.last img').evaluate((img) => img.decode());
  await shot(page, 'phone-offline');
  await page.getByRole('link', { name: 'Histórico', exact: true }).click();
  await page.getByText(/^Sem conexão\. Gráficos guardados das/).waitFor();
  await page.locator('.figure .line').nth(3).waitFor();

  // Back again: nothing was queued, and the request is still open.
  const again = await greenhouse('thirsty', demo.at);
  t.after(again.stop);
  await page.getByText('Conectado').waitFor({ timeout: 20_000 });
  await page.getByRole('link', { name: 'Agora', exact: true }).click();
  await page.getByRole('button', { name: 'Feito', disabled: false }).waitFor();
  assert.deepEqual(sent, []);
});

test('an answer that never arrives changes nothing', async (t) => {
  const demo = await greenhouse('thirsty');
  t.after(demo.stop);
  const { page } = await open(t, demo.url, sizes.phone);
  await page.route('**/dismiss', (route) => route.abort());
  await page.getByRole('button', { name: 'Ignorar' }).click();
  await page.getByText(/^Sem resposta do core/).waitFor();
  assert.ok(await page.getByRole('button', { name: 'Feito' }).isEnabled());
  await page.unroute('**/dismiss');
  await page.getByRole('button', { name: 'Ignorar' }).click();
  await page.getByText(/^Ignorado, /).waitFor();
});

describe('other days', () => {
  test('a link from the phone opens its request, also after it was answered', async (t) => {
    const demo = await greenhouse('two');
    t.after(demo.stop);
    const { page } = await open(t, `${demo.url}/requests/1`, sizes.phone);
    await page.getByText(/^(Feito|Ignorado), /).waitFor();
    await fits(page);
    await page.getByRole('button', { name: 'Vaso 2' }).click();
    await page.getByRole('link', { name: /^Umidade do solo: 5\d%/ }).waitFor();
  });

  test('old readings say when they are from', async (t) => {
    const demo = await greenhouse('silent');
    t.after(demo.stop);
    const { page } = await open(t, demo.url, sizes.phone);
    await page.getByRole('heading', { level: 1, name: 'A placa parou de mandar leituras' }).waitFor();
    await page.getByRole('link', { name: /^Umidade do solo: 5\d%, (das|de ontem,) \d\d:\d\d/ }).waitFor();
    await shot(page, 'phone-silent');
  });

  test('before the first board there is an empty pot', async (t) => {
    const demo = await greenhouse('empty');
    t.after(demo.stop);
    const { page } = await open(t, demo.url, sizes.phone);
    await page.getByRole('heading', { level: 1, name: 'Nenhuma placa mandou leitura ainda' }).waitFor();
    await page.getByRole('link', { name: 'Fotos', exact: true }).click();
    await page.getByText('Nenhuma foto ainda').waitFor();
  });
});
