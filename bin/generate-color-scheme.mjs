// Generates ui/uix/web/color_scheme.css, the Material 3 color roles of SimpleDMS at standard and
// medium contrast in light and dark themes.
//
// Run `npm run generate-color-scheme` after changing the colors below, then rebuild Tailwind.
// See docs/adrs/2026.12-frame_layout_and_color_scheme.md.
//
// The teal, cyan and green roles are the brand's own values. Only the neutral and error roles are
// calculated.

import fs from 'node:fs';
import path from 'node:path';
import {
	argbFromHex, blueFromArgb, DynamicScheme, greenFromArgb, Hct, MaterialDynamicColors,
	redFromArgb, TonalPalette,
} from '@material/material-color-utilities';

const outputPath = path.join(import.meta.dirname, '../ui/uix/web/color_scheme.css');

const brandTeal = Hct.fromInt(argbFromHex('#008379'));
const brandCyan = Hct.fromInt(argbFromHex('#008092'));

// The primary and tertiary containers look the same in both themes and are dark enough for white
// text. The secondary container fills selected items, chips and tonal buttons. It is a muted cyan,
// deep in the dark theme and pale in the light one, so that a selected item does not compete with
// the primary action.
const containerRoles = {
	primaryContainer: '#008379',
	onPrimaryContainer: '#ffffff',
	tertiaryContainer: '#008564',
	onTertiaryContainer: '#ffffff',
};

// Theme Builder exported the other roles at medium contrast, so both contrast levels use them.
const accentRoles = {
	light: {
		...containerRoles,
		primary: '#004c46',
		surfaceTint: '#006a62',
		onPrimary: '#ffffff',
		secondary: '#125864',
		onSecondary: '#ffffff',
		secondaryContainer: '#cae8ef',
		onSecondaryContainer: '#004954',
		tertiary: '#004d39',
		onTertiary: '#ffffff',
		inversePrimary: '#6ad8cc',
		primaryFixed: '#008379',
		onPrimaryFixed: '#ffffff',
		primaryFixedDim: '#006860',
		onPrimaryFixedVariant: '#ffffff',
		secondaryFixed: '#008092',
		onSecondaryFixed: '#ffffff',
		secondaryFixedDim: '#006674',
		onSecondaryFixedVariant: '#ffffff',
		tertiaryFixed: '#008564',
		onTertiaryFixed: '#ffffff',
		tertiaryFixedDim: '#00694e',
		onTertiaryFixedVariant: '#ffffff',
	},
	dark: {
		...containerRoles,
		primary: '#6eddd0',
		surfaceTint: '#6ad8cc',
		onPrimary: '#001a18',
		secondary: '#add9e4',
		onSecondary: '#001e24',
		secondaryContainer: '#234f58',
		onSecondaryContainer: '#ffffff',
		tertiary: '#75deb7',
		onTertiary: '#001b12',
		inversePrimary: '#00514b',
		primaryFixed: '#87f5e8',
		onPrimaryFixed: '#001512',
		primaryFixedDim: '#6ad8cc',
		onPrimaryFixedVariant: '#003e39',
		secondaryFixed: '#a2eeff',
		onSecondaryFixed: '#001418',
		secondaryFixedDim: '#66d6eb',
		onSecondaryFixedVariant: '#003c45',
		tertiaryFixed: '#8ef6ce',
		onTertiaryFixed: '#00150d',
		tertiaryFixedDim: '#71dab3',
		onTertiaryFixedVariant: '#003f2d',
	},
};

const palettes = {
	primaryPalette: TonalPalette.fromInt(brandTeal.toInt()),
	secondaryPalette: TonalPalette.fromInt(brandCyan.toInt()),
	tertiaryPalette: TonalPalette.fromInt(argbFromHex('#008564')),
	neutralPalette: TonalPalette.fromHueAndChroma(brandCyan.hue, 4),
	neutralVariantPalette: TonalPalette.fromHueAndChroma(brandCyan.hue, 8),
};

// Variant is not exported by material-color-utilities 0.3.0; this is its value for tonal spot.
const variantTonalSpot = 2;

const roles = [
	'primary', 'surfaceTint', 'onPrimary', 'primaryContainer', 'onPrimaryContainer',
	'secondary', 'onSecondary', 'secondaryContainer', 'onSecondaryContainer',
	'tertiary', 'onTertiary', 'tertiaryContainer', 'onTertiaryContainer',
	'error', 'onError', 'errorContainer', 'onErrorContainer',
	'background', 'onBackground', 'surface', 'onSurface', 'surfaceVariant', 'onSurfaceVariant',
	'outline', 'outlineVariant', 'shadow', 'scrim', 'inverseSurface', 'inverseOnSurface',
	'inversePrimary', 'primaryFixed', 'onPrimaryFixed', 'primaryFixedDim', 'onPrimaryFixedVariant',
	'secondaryFixed', 'onSecondaryFixed', 'secondaryFixedDim', 'onSecondaryFixedVariant',
	'tertiaryFixed', 'onTertiaryFixed', 'tertiaryFixedDim', 'onTertiaryFixedVariant',
	'surfaceDim', 'surfaceBright', 'surfaceContainerLowest', 'surfaceContainerLow',
	'surfaceContainer', 'surfaceContainerHigh', 'surfaceContainerHighest',
];

// Material's contrast levels. An operating system asking for more contrast gets medium contrast.
const standardContrast = 0;
const mediumContrast = 0.5;

function rule(contrastLevel, isDark, indent) {
	const accents = isDark ? accentRoles.dark : accentRoles.light;
	const scheme = new DynamicScheme({
		sourceColorArgb: brandTeal.toInt(), variant: variantTonalSpot, contrastLevel, isDark, ...palettes,
	});
	const declarations = roles.map(role => {
		const argb = accents[role]
			? argbFromHex(accents[role])
			: scheme.getArgb(MaterialDynamicColors[role]);
		const name = role.replace(/[A-Z]/g, c => '-' + c.toLowerCase());
		// Without the rgb() wrapper, so that Tailwind can apply an alpha channel.
		const value = `${redFromArgb(argb)} ${greenFromArgb(argb)} ${blueFromArgb(argb)}`;
		return `${indent}\t--md-sys-color-${name}: ${value};`;
	});
	return `${indent}:root {\n${declarations.join('\n')}\n${indent}}`;
}

const css = `/* Code generated by bin/generate-color-scheme.mjs; DO NOT EDIT. */

@layer base {
${rule(standardContrast, false, '\t')}
	@media (prefers-contrast: more) {
${rule(mediumContrast, false, '\t\t')}
	}
	@media (prefers-color-scheme: dark) {
${rule(standardContrast, true, '\t\t')}
	}
	@media (prefers-color-scheme: dark) and (prefers-contrast: more) {
${rule(mediumContrast, true, '\t\t')}
	}
}
`;

fs.writeFileSync(outputPath, css);
console.log(`Wrote ${path.relative(process.cwd(), outputPath)}`);
