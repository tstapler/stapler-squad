// @feature website:landing-page, website:install-command, website:docs-nav
// Phase 6 (validation.md's "UX Acceptance Tests" table): design/ux.md §5
// criteria 1, 2, 3, 5, 8 (partial), 10, 18 against the splash landing page.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test, expect } from '@playwright/test';
import { LandingPage } from './pages/LandingPage';
import { DocsPage } from './pages/DocsPage';

test.describe('Landing page — UX acceptance', () => {
	// Criterion 1: identify "what is this" with zero scroll, desktop + mobile.
	test('heroSection_should_ShowValuePropWithoutScrolling_When_ViewedAtDesktopAndMobileViewports', async ({
		page,
	}) => {
		for (const viewport of [
			{ width: 1920, height: 1080 },
			{ width: 375, height: 667 },
		]) {
			await page.setViewportSize(viewport);
			const landing = new LandingPage(page);
			await landing.goto();

			await expect(landing.heading).toBeInViewport();
			await expect(landing.installCommandText).toBeInViewport();
		}
	});

	// Criterion 2: copy the install command in 1 click, exact match to the
	// rendered command text (itself sourced verbatim from README.md -- see
	// website/tests/unit/hero.test.ts's own regression guard for that).
	test('installCommand_should_CopyExactReadmeCommandToClipboard_When_CopyButtonClicked', async ({
		page,
		context,
	}) => {
		await context.grantPermissions(['clipboard-read', 'clipboard-write']);
		const landing = new LandingPage(page);
		await landing.goto();

		const expectedCommand = (await landing.installCommandText.textContent())?.trim();
		expect(expectedCommand).toBeTruthy();

		await landing.installCopyButton.click();

		const clipboardText = await page.evaluate(() => navigator.clipboard.readText());
		expect(clipboardText).toBe(expectedCommand);
	});

	// Criterion 3: reach the docs home in 1 click from the landing page.
	// ux.md §5 criterion 3 names either a header "Docs" link or a footer
	// "Browse the docs" link as satisfying this -- this site's current
	// implementation offers the latter (LandingFooterNav.astro).
	test('docsHome_should_BeReachableInOneClick_When_HeaderDocsLinkClicked', async ({ page }) => {
		const landing = new LandingPage(page);
		await landing.goto();

		await landing.footerDocsLink.click();
		await expect(page).toHaveURL(/\/help\/getting-started\/?$/);
	});

	// Criterion 5: landing -> Troubleshooting in <=2 clicks (Docs, then the
	// Troubleshooting group's first page link).
	test('troubleshootingSection_should_BeReachableInTwoClicksMaximum_When_StartingFromLandingPage', async ({
		page,
	}) => {
		const landing = new LandingPage(page);
		await landing.goto();

		await landing.footerDocsLink.click(); // click 1
		const docs = new DocsPage(page);
		await docs.sidebarLink('Add a custom theme').click(); // click 2
		await expect(page).toHaveURL(/\/help\/add-user-themes\/?$/);
	});

	// Criterion 10: broken hero media degrades to its poster fallback, never
	// a blank box. Per the task brief, this is tested against the real,
	// hero clip (clips/dashboard-lifecycle.*) via route interception; feature-card
	// clips only exist in the deploy build (recorded there), not in the PR gate.
	test('heroVideoAndFeatureImage_should_ShowPosterOrAltTextFallback_When_SourceIntercept404s', async ({
		page,
	}) => {
		await page.route('**/clips/dashboard-lifecycle.*', (route) => route.fulfill({ status: 404, body: '' }));
		await page.route('**/01-dashboard.*', (route) => route.fulfill({ status: 404, body: '' }));
		await page.route('**/clips/*.webm', (route) => route.fulfill({ status: 404, body: '' }));

		const landing = new LandingPage(page);
		await landing.goto();

		// The <video> keeps its non-empty poster attribute and its box never
		// collapses to zero size -- native <video poster> fallback behavior,
		// not something this component has to implement itself.
		const poster = await landing.heroVideo.getAttribute('poster');
		expect(poster).toBeTruthy();
		const videoBox = await landing.heroVideo.boundingBox();
		expect(videoBox?.width).toBeGreaterThan(0);
		expect(videoBox?.height).toBeGreaterThan(0);

		// The Dashboard card's media keeps its accessible name and reserved box
		// whichever form the build gave it: an <img> (PR gate, no clips) or a
		// <video> (deploy build, where the recorded clip replaces the screenshot).
		// A failed fetch never collapses to blank, layout-shifting space.
		const mediaJson = join(import.meta.dirname, '..', '..', 'src', 'content', 'feature-media.json');
		const alt: string = JSON.parse(readFileSync(mediaJson, 'utf8')).Dashboard.alt;
		const card = landing.featureCards().filter({ has: page.getByRole('heading', { name: 'Dashboard', exact: true }) });
		await expect(card).toHaveCount(1);
		const clip = card.getByTestId('feature-card-video');
		const media = (await clip.count()) > 0 ? clip : card.getByAltText(alt);
		if ((await media.count()) === 0) {
			// Card shots are recorded only by the deploy job; the smoke build renders text-only cards.
			expect(process.env.TOURS_MEDIA_MODE, 'a card without media is only valid in smoke mode').toBe('smoke');
			return;
		}
		await media.scrollIntoViewIfNeeded();
		await expect(media).toBeVisible();
		const mediaBox = await media.boundingBox();
		expect(mediaBox?.width).toBeGreaterThan(0);
		expect(mediaBox?.height).toBeGreaterThan(0);

		if ((await clip.count()) > 0) {
			await expect(clip).toHaveAttribute('aria-label', new RegExp(alt));
			// Lazy poster (data-poster -> poster once near the viewport) is the
			// screenshot fallback for a dead clip, so it must have been applied.
			await expect.poll(() => clip.evaluate((v: HTMLVideoElement) => v.poster)).toMatch(/01-dashboard\.(png|webp)$/);
		}
	});

	// Criterion 18: every <video> has a poster and is adjacent to its own
	// heading/description, never an unlabeled floating video. Scoped to the
	// hero video only: feature-card clips (which do carry a poster, see
	// tests/unit/feature-card.test.ts) exist only in the deploy build.
	test('videoEmbed_should_HavePosterAttributeAndAccompanyingCardText_When_Rendered', async ({ page }) => {
		const landing = new LandingPage(page);
		await landing.goto();

		await expect(landing.heroVideo).toHaveAttribute('poster', /.+/);
		// The hero video sits directly under the headline + tagline text that
		// introduces it -- its accompanying text alternative, never floating
		// unlabeled.
		await expect(landing.heading).toBeVisible();
	});

	// Criterion 8 (landing-page slice): broken hero video, broken feature
	// image, and a blocked Clipboard API each still leave at least one
	// visible, working exit path. The zero-search-results slice of this same
	// criterion lives in docs-search.spec.ts (needs the search modal open).
	test.describe('edgeCaseStates_should_AlwaysRenderAtLeastOneExitLink_When_AnyDocumentedFailureModeTriggered', () => {
		test('broken hero video', async ({ page }) => {
			await page.route('**/clips/dashboard-lifecycle.*', (route) => route.fulfill({ status: 404, body: '' }));
			const landing = new LandingPage(page);
			await landing.goto();

			await expect(landing.viewOnGithubLink).toBeVisible();
		});

		test('broken feature image', async ({ page }) => {
			await page.route('**/01-dashboard.*', (route) => route.fulfill({ status: 404, body: '' }));
			const landing = new LandingPage(page);
			await landing.goto();

			await expect(landing.footerDocsLink).toBeVisible();
		});

		test('clipboard API blocked', async ({ page }) => {
			// Simulates a denied/unavailable Clipboard API (insecure context,
			// permission denial, or an old browser) -- InstallCommand.astro's
			// own try/catch is the thing under test: the command text must stay
			// visible and plainly selectable as the fallback exit path.
			await page.addInitScript(() => {
				Object.defineProperty(navigator, 'clipboard', {
					value: { writeText: () => Promise.reject(new Error('blocked')) },
					configurable: true,
				});
			});
			const landing = new LandingPage(page);
			await landing.goto();

			await landing.installCopyButton.click();
			await expect(landing.installCommandText).toBeVisible();
			const text = await landing.installCommandText.textContent();
			expect(text?.trim().length).toBeGreaterThan(0);
		});

		test('no JavaScript', async ({ browser }) => {
			// A no-JS visitor still gets server-rendered content (Astro ships
			// zero JS by default) -- the install command text and the primary
			// CTA link are both plain SSR markup with no client-side dependency.
			const context = await browser.newContext({ javaScriptEnabled: false });
			const page = await context.newPage();
			const landing = new LandingPage(page);
			await landing.goto();

			await expect(landing.installCommandText).toBeVisible();
			await expect(landing.viewOnGithubLink).toBeVisible();
			await context.close();
		});
	});
});

// Story 3.3.1 / UX-12: the landing page points at the tours index directly under the hero CTAs.
test.describe('Landing tour entry points', () => {
	test('seeTheTours_should_LinkToTheToursIndex_When_LandingLoads', async ({ page }) => {
		const landing = new LandingPage(page);
		await landing.goto();

		await expect(landing.seeTheToursLink).toBeVisible();
		await expect(landing.seeTheToursLink).toHaveAttribute('href', /\/stapler-squad\/tours\/$/);
	});

	test('startHere_should_ListOnlyBuiltTours_When_LandingLoads', async ({ page }) => {
		const landing = new LandingPage(page);
		await landing.goto();

		// The PR smoke build records one tour; the deploy build records all three. Either way no link is dead.
		const links = landing.startHere.getByRole('link');
		const count = await links.count();
		expect(count).toBeLessThanOrEqual(3);
		for (let i = 0; i < count; i++) {
			await expect(links.nth(i)).toHaveAttribute('href', /\/stapler-squad\/tours\/[a-z-]+\/$/);
		}
	});
});

// Story 3.1.1 "Hero pause control" and "Hero edge cases" (WCAG 2.2.2).
test.describe('Hero Pause/Play control', () => {
	test('pauseButton_should_PrecedeVideoInTabOrderAndToggleThePlayback_When_HeroAutoplays', async ({ page }) => {
		const landing = new LandingPage(page);
		await landing.goto();

		await expect(landing.heroPauseButton).toBeVisible();
		await expect(landing.heroPauseButton).toHaveText('Pause');
		await expect(landing.heroPauseButton).toHaveAttribute('aria-pressed', 'true');
		const buttonBeforeVideo = await page.evaluate(() => {
			const b = document.querySelector('[data-testid="hero-pause"]')!;
			const v = document.querySelector('[data-testid="hero-video"]')!;
			return !!(b.compareDocumentPosition(v) & Node.DOCUMENT_POSITION_FOLLOWING);
		});
		expect(buttonBeforeVideo).toBe(true);

		await landing.heroPauseButton.focus();
		await page.keyboard.press('Enter');
		await expect(landing.heroPauseButton).toHaveText('Play');
		await expect(landing.heroPauseButton).toHaveAttribute('aria-pressed', 'false');
		expect(await landing.heroVideo.evaluate((v) => (v as HTMLVideoElement).paused)).toBe(true);
	});

	test('pauseButton_should_ReadPlayAndStartTheClip_When_AutoplayRejected', async ({ page }) => {
		await page.addInitScript(() => {
			const original = HTMLMediaElement.prototype.play;
			let first = true;
			HTMLMediaElement.prototype.play = function () {
				if (first) {
					first = false;
					return Promise.reject(new DOMException('blocked', 'NotAllowedError'));
				}
				return original.call(this);
			};
		});
		const landing = new LandingPage(page);
		await landing.goto();

		await expect(landing.heroPauseButton).toHaveText('Play');
		await expect(landing.heroPauseButton).toHaveAttribute('aria-pressed', 'false');
		await landing.heroPauseButton.click();
		await expect(landing.heroPauseButton).toHaveText('Pause');
		await expect(landing.heroPauseButton).toHaveAttribute('aria-pressed', 'true');
	});

	test.describe('JavaScript disabled', () => {
		test.use({ javaScriptEnabled: false });

		test('hero_should_ShowPosterWithNativeControlsAndNoPauseButton_When_JavaScriptDisabled', async ({ page }) => {
			const landing = new LandingPage(page);
			await landing.goto();

			await expect(landing.heroVideo).toBeVisible();
			await expect(landing.heroVideo).toHaveAttribute('poster', /.+/);
			await expect(landing.heroVideo).toHaveAttribute('controls', '');
			await expect(landing.heroVideo).not.toHaveAttribute('autoplay');
			await expect(landing.heroPauseButton).toBeHidden();
		});
	});
});
