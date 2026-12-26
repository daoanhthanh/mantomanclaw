import { useState, useCallback, useRef } from "react";
import { useHttp } from "@/hooks/use-ws";

export interface VerifyResult {
  valid: boolean;
  error?: string;
  dimensions?: number;
  dimension_mismatch?: boolean; // true when output dims != 1536
}

export function useProviderVerify() {
  const http = useHttp();
  const [verifying, setVerifying] = useState(false);
  const [result, setResult] = useState<VerifyResult | null>(null);
  // Sequence guard: a response is applied only while it is still the latest
  // request. reset() bumps the sequence so late responses from a previous
  // provider/model pair are dropped instead of leaking into the new one.
  const requestSeq = useRef(0);

  const verify = useCallback(
    async (providerId: string, model: string) => {
      const seq = ++requestSeq.current;
      setVerifying(true);
      setResult(null);
      try {
        const res = await http.post<VerifyResult>(
          `/v1/providers/${providerId}/verify`,
          { model },
        );
        if (seq === requestSeq.current) setResult(res);
        return res;
      } catch (err) {
        const r: VerifyResult = {
          valid: false,
          error: err instanceof Error ? err.message : "Verification failed",
        };
        if (seq === requestSeq.current) setResult(r);
        return r;
      } finally {
        if (seq === requestSeq.current) setVerifying(false);
      }
    },
    [http],
  );

  const reset = useCallback(() => {
    requestSeq.current += 1;
    setResult(null);
    setVerifying(false);
  }, []);

  // Verify embedding model
  const [embVerifying, setEmbVerifying] = useState(false);
  const [embResult, setEmbResult] = useState<VerifyResult | null>(null);

  const verifyEmbedding = useCallback(
    async (providerId: string, model?: string, dimensions?: number) => {
      setEmbVerifying(true);
      setEmbResult(null);
      try {
        const body: Record<string, unknown> = {};
        if (model) body.model = model;
        if (dimensions && dimensions > 0) body.dimensions = dimensions;
        const res = await http.post<VerifyResult>(
          `/v1/providers/${providerId}/verify-embedding`,
          body,
        );
        setEmbResult(res);
        return res;
      } catch (err) {
        const r: VerifyResult = {
          valid: false,
          error: err instanceof Error ? err.message : "Verification failed",
        };
        setEmbResult(r);
        return r;
      } finally {
        setEmbVerifying(false);
      }
    },
    [http],
  );

  const resetEmb = useCallback(() => setEmbResult(null), []);

  return { verify, verifying, result, reset, verifyEmbedding, embVerifying, embResult, resetEmb };
}
