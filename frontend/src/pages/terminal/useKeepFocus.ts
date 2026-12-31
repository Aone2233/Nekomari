import { useCallback, useLayoutEffect, useRef } from "react";

/**
 * A new listing takes the rows away, and the field for a name goes with the key that ends
 * it. The focus goes with them, and on `<body>` no key reaches the file manager any more.
 *
 * Call the returned function right before such a change. If the focus is lost with it, the
 * nearest element around it that is still there takes it.
 */
export function useKeepFocus() {
  const aroundRef = useRef<HTMLElement[]>([]);

  useLayoutEffect(() => {
    const around = aroundRef.current;
    aroundRef.current = [];
    for (const element of around) {
      if (document.activeElement !== document.body) return;
      element.focus({ preventScroll: true });
    }
  });

  return useCallback(() => {
    aroundRef.current = [];
    for (let element = document.activeElement; element && element !== document.body; element = element.parentElement) {
      if (element instanceof HTMLElement) aroundRef.current.push(element);
    }
  }, []);
}
