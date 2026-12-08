// Tour page and sidebar behaviour a visitor relies on, checked in built HTML.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { JSDOM } from 'jsdom';
import { afterAll, describe, expect, it } from 'vitest';
import { buildWithFixtures, fixtureSteps, manifestFor, tourMdx, type FixtureBuild } from '../helpers/tour-fixture.ts';

// File names sort opposite to tour.order.
const FIRST = 'zz-b';
const SECOND = 'zz-a';

describe('tour page UX', () => {
	let built: FixtureBuild;
	afterAll(() => built?.cleanup());
	const steps = fixtureSteps(3).map((s, i) => (i === 0 ? { ...s, quote: 'feature/quoted-branch' } : s));

	it('tourPage_should_OrderSidebarListStepsAndLinkShots_When_Built', () => {
		built = buildWithFixtures({
			tours: { [FIRST]: tourMdx({ clip: FIRST, order: 1, title: 'First tour', steps }), [SECOND]: tourMdx({ clip: FIRST, order: 2, title: 'Second tour', steps }) },
			manifest: manifestFor({ clip: FIRST }),
			clipName: FIRST,
		});
		expect(built.status, built.output).toBe(0);
		const doc = new JSDOM(readFileSync(join(built.outDir, 'tours', FIRST, 'index.html'), 'utf8')).window.document;

		const sidebar = [...doc.querySelectorAll('#starlight__sidebar a')].map((a) => a.getAttribute('href')!);
		const tourLinks = sidebar.filter((h) => h.includes('/tours/'));
		expect(tourLinks.map((h) => h.split('/tours/')[1])).toEqual(['', `${FIRST}/`, `${SECOND}/`]);

		const toc = [...doc.querySelectorAll('starlight-toc a')].map((a) => a.getAttribute('href'));
		expect(toc).toEqual(['#_top', '#step-1', '#step-2', '#step-3', '#tour-try-heading']);
		for (const href of toc.slice(1)) expect(doc.querySelector(href!), href!).not.toBeNull();

		for (const figure of doc.querySelectorAll('figure[data-testid="tour-shot"]')) {
			expect(figure.querySelector('a.tour-shot-link')?.getAttribute('href')).toBe(figure.querySelector('img')!.getAttribute('src'));
		}
		expect(doc.querySelector('[data-testid="tour-quote"]')?.hasAttribute('hidden')).toBe(true);
	}, 120_000);
});
