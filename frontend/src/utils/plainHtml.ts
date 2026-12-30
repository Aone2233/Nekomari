import DOMPurify from "dompurify";

const TAGS = [
  "a", "b", "blockquote", "br", "code", "div", "em", "h1", "h2", "h3", "h4", "h5", "h6", "hr",
  "i", "li", "ol", "p", "pre", "s", "small", "span", "strong", "table", "tbody", "td", "th",
  "thead", "tr", "u", "ul",
  "body", // what DOMPurify parses the text into; it is not part of the result
];

/**
 * Reduces foreign HTML to simple formatting and links. What is left runs nothing, loads
 * nothing and, without styles and classes, cannot cover the page around it.
 */
export function plainHtml(html: string): { html: string; reduced: boolean } {
  const plain = DOMPurify.sanitize(html, {
    ALLOWED_TAGS: TAGS,
    ALLOWED_ATTR: ["href", "target", "title"],
  });
  return { html: plain, reduced: DOMPurify.removed.length > 0 };
}
