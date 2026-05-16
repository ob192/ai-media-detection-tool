const SITE_URL = process.env.NEXT_PUBLIC_SITE_URL ?? "https://lens.example.com";

const webApplicationSchema = {
    "@context": "https://schema.org",
    "@type": "WebApplication",
    name: "Lens",
    url: SITE_URL,
    description:
        "Detect AI-generated images and remove C2PA Content Credentials embedded by LinkedIn, Adobe, and other platforms. Strips EXIF data, XMP sidecar tags, and hidden metadata trails.",
    applicationCategory: "MultimediaApplication",
    operatingSystem: "Any",
    browserRequirements: "Requires JavaScript",
    offers: {
        "@type": "Offer",
        price: "0",
        priceCurrency: "USD",
    },
    featureList: [
        "AI-generated image detection",
        "C2PA Content Credentials removal",
        "LinkedIn AI metadata removal",
        "Adobe Content Credentials removal",
        "EXIF metadata stripping",
        "XMP sidecar data removal",
        "Generator fingerprint detection",
        "Support for PNG, JPEG, WebP, HEIC, AVIF, TIFF, GIF",
        "Files auto-deleted after 30 minutes",
        "No account required",
    ],
    screenshot: `${SITE_URL}/og-image.png`,
};

const faqSchema = {
    "@context": "https://schema.org",
    "@type": "FAQPage",
    mainEntity: [
        {
            "@type": "Question",
            name: "What are C2PA Content Credentials and why does LinkedIn add them to images?",
            acceptedAnswer: {
                "@type": "Answer",
                text: "C2PA (Coalition for Content Provenance and Authenticity) Content Credentials are hidden metadata chunks embedded into image files to signal provenance — including whether the image was AI-generated. LinkedIn, Adobe, and other platforms automatically attach these credentials to images created or edited with AI tools. They appear as invisible JUMBF chunks inside the file and can be detected with forensic tools like Lens.",
            },
        },
        {
            "@type": "Question",
            name: "Can I remove C2PA Content Credentials added by LinkedIn?",
            acceptedAnswer: {
                "@type": "Answer",
                text: "Yes. Lens's Clean mode strips all JUMBF chunks, C2PA Content Credentials, XMP sidecar data, and other provenance metadata from your image. If LinkedIn or another platform added an AI label to your image by mistake, you can upload it to Lens and download a fully cleaned version with those credentials removed.",
            },
        },
        {
            "@type": "Question",
            name: "How does Lens detect AI-generated images?",
            acceptedAnswer: {
                "@type": "Answer",
                text: "Lens analyzes multiple signals simultaneously: C2PA provenance markers, EXIF metadata inconsistencies, generative model fingerprints, and latent-space artifacts. It cross-references these signals to produce a confidence-scored verdict — Possible, Probable, or Definite — and lists each signal that triggered the detection.",
            },
        },
        {
            "@type": "Question",
            name: "Is my image stored after uploading?",
            acceptedAnswer: {
                "@type": "Answer",
                text: "No. All uploaded files and results are automatically and permanently deleted after 30 minutes. Nothing is persisted beyond your session.",
            },
        },
        {
            "@type": "Question",
            name: "What image formats does Lens support?",
            acceptedAnswer: {
                "@type": "Answer",
                text: "Lens supports PNG, JPEG, WebP, HEIC, HEIF, AVIF, TIFF, and GIF — all major modern image formats. Maximum file size is 20 MB.",
            },
        },
        {
            "@type": "Question",
            name: "What metadata does the Clean mode remove?",
            acceptedAnswer: {
                "@type": "Answer",
                text: "Clean mode strips JUMBF chunks, C2PA Content Credentials (including those added by LinkedIn and Adobe), XMP sidecar data, EXIF tags, generator-embedded metadata, and other hidden provenance information from your image file.",
            },
        },
        {
            "@type": "Question",
            name: "How accurate is the AI image detection?",
            acceptedAnswer: {
                "@type": "Answer",
                text: "Lens uses multi-signal forensic analysis to provide confidence-scored results (possible, probable, or definite). Results include which specific signals triggered the detection, giving you full transparency into the verdict.",
            },
        },
        {
            "@type": "Question",
            name: "Is Lens free to use?",
            acceptedAnswer: {
                "@type": "Answer",
                text: "Yes, Lens is completely free. No account or sign-up is required.",
            },
        },
    ],
};

const breadcrumbSchema = {
    "@context": "https://schema.org",
    "@type": "BreadcrumbList",
    itemListElement: [
        {
            "@type": "ListItem",
            position: 1,
            name: "Home",
            item: SITE_URL,
        },
    ],
};

export default function JsonLd() {
    return (
        <>
            <script
                type="application/ld+json"
                dangerouslySetInnerHTML={{ __html: JSON.stringify(webApplicationSchema) }}
            />
            <script
                type="application/ld+json"
                dangerouslySetInnerHTML={{ __html: JSON.stringify(faqSchema) }}
            />
            <script
                type="application/ld+json"
                dangerouslySetInnerHTML={{ __html: JSON.stringify(breadcrumbSchema) }}
            />
        </>
    );
}