import DOMPurify from "dompurify";
import { memo, type ReactNode } from "react";

const colorDocs = "https://www.radix-ui.com/themes/docs/theme/color";

// Keep the formatting used in all five catalogs. Translators supply text,
// while React owns the classes, link destination and window policy.
function renderChildren(parent: Node): ReactNode[] {
  return Array.from(parent.childNodes, (node, key) => {
    if (node.nodeType === Node.TEXT_NODE) return node.textContent;
    const children = renderChildren(node);
    switch (node.nodeName) {
      case "B":
      case "STRONG":
        return <strong key={key}>{children}</strong>;
      case "BR":
        return <br key={key} />;
      case "P":
        return <span className="block" key={key}>{children}</span>;
      case "H2":
        return <span role="heading" aria-level={2} className="block text-lg font-bold" key={key}>{children}</span>;
      case "LABEL":
        return <span className="bg-accent-a5 rounded-sm" key={key}>{children}</span>;
      case "A":
        if (node instanceof Element && node.getAttribute("href") === colorDocs) {
          return <a key={key} href={colorDocs} target="_blank" rel="noopener noreferrer">{children}</a>;
        }
        return children;
      default:
        return null;
    }
  });
}

export const LocaleHint = memo(function LocaleHint({ text, className }: {
  text: string;
  className?: string;
}) {
  const fragment = DOMPurify.sanitize(text, {
    ALLOWED_TAGS: ["strong", "b", "br", "p", "h2", "label", "a"],
    ALLOWED_ATTR: ["href"],
    ALLOW_DATA_ATTR: false,
    ALLOW_ARIA_ATTR: false,
    RETURN_DOM_FRAGMENT: true,
  });
  // dompurify 3.5 documents null here: the input could not be parsed (malformed
  // XHTML). React escapes a text child, so the fallback cannot inject markup either
  // -- it just cannot carry the catalog's formatting, which is visible rather than a
  // crash on `null.childNodes`.
  return <span className={className}>{fragment ? renderChildren(fragment) : text}</span>;
});
