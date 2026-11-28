import type { NextConfig } from "next";

/**
 * The admin is its own Next.js "zone", served under /admin. In production the
 * storefront rewrites /admin/* to this app (Next.js Multi-Zones), so both
 * share one domain and the admin cookies stay scoped to /admin.
 */
const nextConfig: NextConfig = {
	basePath: "/admin",
	poweredByHeader: false,
	images: { remotePatterns: [{ protocol: "https", hostname: "images.unsplash.com" }] },
};

export default nextConfig;
