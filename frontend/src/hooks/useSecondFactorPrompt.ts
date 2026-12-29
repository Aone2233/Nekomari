import { useCallback, useEffect, useRef, useState } from "react";
import type { SecondFactorRefusal } from "@/lib/secondFactor";

/** Turns the code dialog into a promise a request loop can await. */
export function useSecondFactorPrompt() {
  const [refusal, setRefusal] = useState<SecondFactorRefusal | null>(null);
  const resolver = useRef<((code: string | null) => void) | null>(null);

  const answer = useCallback((code: string | null) => {
    const resolve = resolver.current;
    resolver.current = null;
    setRefusal(null);
    resolve?.(code);
  }, []);

  const ask = useCallback(
    (reason: SecondFactorRefusal) =>
      new Promise<string | null>((resolve) => {
        resolver.current?.(null);
        resolver.current = resolve;
        setRefusal(reason);
      }),
    [],
  );

  // Leaving the page counts as declining, so a staged upload is released now
  // instead of waiting for the server to expire it.
  useEffect(
    () => () => {
      resolver.current?.(null);
      resolver.current = null;
    },
    [],
  );

  return { refusal, ask, answer };
}
