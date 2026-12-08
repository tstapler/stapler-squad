// Tour steps are rendered from frontmatter, so Starlight's Markdown-derived table
// of contents cannot see them; add them here.
import { defineRouteMiddleware } from '@astrojs/starlight/route-data';
import { tourToc } from './lib/tours/nav';

export const onRequest = defineRouteMiddleware((context) => {
	const route = context.locals.starlightRoute;
	const tour = route.entry.data.tour;
	if (!tour || !route.toc) return;
	route.toc.items = tourToc(route.toc.items, tour.steps);
});
