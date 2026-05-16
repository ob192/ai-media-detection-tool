import type { Metadata } from "next";
import { Roboto, Roboto_Mono } from "next/font/google";
import "@/styles/globals.css";

const roboto = Roboto({
  subsets: ["latin"],
  weight: ["300", "400", "500", "700"],
  variable: "--font-sans",
});

const robotoMono = Roboto_Mono({
  subsets: ["latin"],
  weight: ["400", "500", "700"],
  variable: "--font-mono",
});

const SITE_URL = process.env.NEXT_PUBLIC_SITE_URL!!;

export const metadata: Metadata = {
  metadataBase: new URL(SITE_URL),

  title: {
    default: "Lens — AI Image Detector & C2PA Metadata Remover",
    template: "%s | Lens",
  },
  description:
      "Detect AI-generated images and remove C2PA Content Credentials added by LinkedIn, Adobe, and AI platforms. Strip EXIF data, XMP sidecar tags, and hidden metadata trails. Free, private — files auto-deleted after 30 minutes.",

  keywords: [
    "remove LinkedIn Content Credentials",
    "remove C2PA metadata",
    "C2PA Content Credentials remover",
    "AI image detector",
    "detect AI generated images",
    "AI art detector",
    "strip C2PA from image",
    "LinkedIn AI label remover",
    "EXIF data stripper",
    "image metadata remover",
    "remove AI watermark from image",
    "Content Credentials Adobe",
    "is this image AI generated",
    "AI photo checker",
    "remove AI tag from image",
  ],

  authors: [{ name: "Lens" }],
  creator: "Lens",
  publisher: "Lens",

  alternates: {
    canonical: "/",
  },

  openGraph: {
    type: "website",
    url: SITE_URL,
    siteName: "Lens",
    title: "Lens — Detect AI Images & Remove C2PA Content Credentials",
    description:
        "LinkedIn and Adobe embed hidden C2PA Content Credentials into AI-generated images. Lens detects them — and strips them if it was a mistake. Free, private, no storage.",
    locale: "en_US",
    images: [
      {
        url: "/og-image.png",
        width: 1200,
        height: 630,
        alt: "Lens — AI Image Detector and C2PA Content Credentials Remover",
      },
    ],
  },

  twitter: {
    card: "summary_large_image",
    title: "Lens — Detect AI Images & Remove C2PA Content Credentials",
    description:
        "LinkedIn adds C2PA metadata to AI images. Lens detects it — and strips it if added by mistake. Free, private, no account needed.",
    images: ["/og-image.png"],
    creator: "@lens_app",
  },

  robots: {
    index: true,
    follow: true,
    googleBot: {
      index: true,
      follow: true,
      "max-video-preview": -1,
      "max-image-preview": "large",
      "max-snippet": -1,
    },
  },

  icons: {
    icon: [
      { url: "/favicon.ico" },
      { url: "/favicon-16x16.png", sizes: "16x16", type: "image/png" },
      { url: "/favicon-32x32.png", sizes: "32x32", type: "image/png" },
    ],
    apple: [{ url: "/apple-touch-icon.png" }],
  },

  manifest: "/site.webmanifest",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
      <html lang="en" className={`${roboto.variable} ${robotoMono.variable}`}>
      <head>
        <link rel="preconnect" href="https://fonts.googleapis.com" />
        <link rel="preconnect" href="https://fonts.gstatic.com" crossOrigin="anonymous" />
      </head>
      <body>{children}</body>
      </html>
  );
}