import { useEffect, useRef } from "react";
import { useLocation } from "react-router-dom";

/**
 * Tells a screen reader where a link inside the app has led. The document is not loaded
 * again, so it would say nothing, and the link that had the focus may be gone.
 *
 * It belongs in a layout, because a live region that arrives with its text is not read.
 */
const PageAnnouncer = () => {
  const { pathname } = useLocation();
  const announced = useRef(pathname);
  const region = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (announced.current === pathname || !region.current) return;
    announced.current = pathname;
    // Most admin pages have no heading, or none yet; the menu names them all.
    const page =
      document.querySelector("main h1") ?? document.querySelector('nav [aria-current="page"]');
    region.current.textContent = page?.textContent ?? "";
  }, [pathname]);

  return <div ref={region} role="status" aria-atomic="false" className="sr-only" />;
};

export default PageAnnouncer;
