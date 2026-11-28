import { brandConfig } from "@/config/brand";
import { STOREFRONT_CONTENT_VERSION, type StorefrontContent } from "@/lib/content/types";

/**
 * Code fallback for all storefront marketing copy.
 * Saleor PageType overrides merge on top when CONTENT_PROVIDER=saleor.
 *
 * English SoT for editorial copy — export to Configurator seed: pnpm content:export-seed
 */
export const defaultStorefrontContent = {
	version: STOREFRONT_CONTENT_VERSION,
	// Single source of truth for channel-wide facts. Copy references these via
	// `{freeShippingThreshold}` / `{returnsWindowDays}` tokens instead of baking the
	// numbers into strings, so the cart math, announcement, and trust labels never drift.
	policies: {
		shipping: {
			freeShippingThreshold: 75,
		},
		returns: {
			windowDays: 30,
		},
	},
	chrome: {
		announcementBar: {
			id: "",
			message: "Free shipping on orders over {freeShippingThreshold}",
			href: null,
			linkLabel: null,
			dismissible: true,
		},
		nav: {
			allProductsLabel: "All",
			viewAllLabel: "View all {label}",
		},
	},
	surfaces: {
		homepage: {
			hero: {
				eyebrow: "New season drop",
				heading: "Made for every stride",
				subheading: brandConfig.tagline,
				primaryCtaLabel: "Shop sneakers",
				// Placeholder stock photo (Unsplash). Replace with our own product photography.
				backgroundImage:
					"https://images.unsplash.com/photo-1549298916-b41d501d3772?auto=format&fit=crop&w=2000&q=80",
			},
			featuredCollection: {
				heading: "Trending now",
				collectionSlug: "featured-products",
				limit: 8,
			},
			categories: {
				heading: "Shop by category",
			},
			photoCredits: [{ name: "Unsplash", href: "https://unsplash.com" }],
			brandStory: {
				heading: "Our story",
				paragraphs: [
					"Stride started with one idea: a sneaker should keep up with your whole day — the run, the commute, the court and the weekend.",
					"We design every pair for comfort first, then make it look good doing it.",
				],
			},
			values: {
				heading: "Why Stride",
				columns: [
					{
						title: "All-day comfort",
						text: "Cushioned midsoles and breathable uppers, tested over real miles.",
					},
					{
						title: "Fast shipping",
						text: "Orders ship within 48 hours, free over {freeShippingThreshold}.",
					},
					{
						title: "Returns",
						text: "Easy returns within {returnsWindowDays} days.",
					},
				],
				columnsDesktop: 3,
			},
			editorial: {
				heading: "Built for the city",
				paragraphs: ["Lightweight everyday sneakers that move from morning run to late-night plans."],
				imagePosition: "right",
				ctaLabel: "Explore the collection",
				// Placeholder stock photo (Unsplash). Replace with our own product photography.
				image: "https://images.unsplash.com/photo-1460353581641-37baddab0fa2?auto=format&fit=crop&w=1600&q=80",
				imageAlt: "White sneakers on a city street",
			},
		},
		products: {
			title: "All Products",
			description: "Browse our full catalog.",
		},
		cart: {
			empty: {
				title: "Your bag is empty",
				body: "Looks like you haven't added anything to your bag yet.",
				ctaLabel: "Start Shopping",
			},
			trust: {
				freeShippingPrefix: "Free delivery over",
				returnsLabel: "{returnsWindowDays}-day returns",
			},
			drawer: {
				title: "Your Bag",
				addForFreeShipping: "Add {amount} more for free shipping",
				freeShippingQualified: "You qualify for free shipping!",
			},
		},
		checkout: {
			emptyCart: {
				title: "Your cart is empty",
				body: "Looks like you haven't added anything to your cart yet.",
				startShoppingLabel: "Start Shopping",
				goBackLabel: "Go back",
			},
			emptySession: {
				title: "Your cart is empty",
				message: "Add items from the store, then return here to complete your purchase.",
			},
			marketingOptInLabel: "Email me with news and offers",
			trust: {
				secureCheckout: "Secure checkout",
				stripeProcessor: "Payments processed by Stripe",
			},
		},
	},
} satisfies StorefrontContent;
