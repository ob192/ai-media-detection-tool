import Header from "@/components/layout/Header";
import Hero from "@/components/layout/Hero";
import Features from "@/components/layout/Features";
import Footer from "@/components/layout/Footer";
import UploadFlow from "./UploadFlow";
import JsonLd from "@/components/seo/JsonLd";
import styles from "@/styles/page.module.css";

export default function Home() {
    return (
        <>
            <JsonLd />
            <main className={styles.main}>
                <div className={styles.bgGrid} aria-hidden="true" />
                <div className={styles.relative}>
                    <Header />
                    <div className={styles.content}>
                        <Hero />
                        <UploadFlow />
                        <Features />
                    </div>
                    <Footer />
                </div>
            </main>
        </>
    );
}