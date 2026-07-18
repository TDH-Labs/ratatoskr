'use client';

import { useEffect, useRef, useState } from 'react';
import { Camera, Clipboard } from 'lucide-react';

// The BarcodeDetector Web API isn't in TypeScript's DOM lib yet.
type BarcodeDetectorLike = {
  detect(source: CanvasImageSource): Promise<Array<{ rawValue: string }>>;
};
declare global {
  interface Window {
    BarcodeDetector?: new (opts: { formats: string[] }) => BarcodeDetectorLike;
  }
}

interface QRScanInputProps {
  /** Called with the raw scanned or pasted text; the caller parses it. */
  onDecode: (text: string) => void;
  pastePlaceholder: string;
}

/**
 * Reusable "scan a QR with the camera, or paste its text" input. Scanning
 * uses the native BarcodeDetector API where available and degrades to
 * paste-only otherwise (notably older Safari). Used by both the Connect-to-
 * a-Node screen and the network-join invite flow.
 */
export default function QRScanInput({ onDecode, pastePlaceholder }: QRScanInputProps) {
  const [pasteBlob, setPasteBlob] = useState('');
  const [scanSupported, setScanSupported] = useState(false);
  const [scanning, setScanning] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const scanActiveRef = useRef(false);

  useEffect(() => {
    setScanSupported(typeof window !== 'undefined' && typeof window.BarcodeDetector !== 'undefined');
  }, []);

  useEffect(() => {
    if (pasteBlob.trim()) onDecode(pasteBlob.trim());
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pasteBlob]);

  const stopScan = () => {
    scanActiveRef.current = false;
    streamRef.current?.getTracks().forEach((t) => t.stop());
    streamRef.current = null;
    setScanning(false);
  };

  useEffect(() => stopScan, []);

  const startScan = async () => {
    setError(null);
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        video: { facingMode: 'environment' },
      });
      streamRef.current = stream;
      scanActiveRef.current = true;
      setScanning(true);
      if (videoRef.current) {
        videoRef.current.srcObject = stream;
        await videoRef.current.play();
      }

      const Detector = window.BarcodeDetector;
      if (!Detector) return;
      const detector = new Detector({ formats: ['qr_code'] });

      const tick = async () => {
        if (!scanActiveRef.current || !videoRef.current) return;
        try {
          const codes = await detector.detect(videoRef.current);
          if (codes.length > 0) {
            onDecode(codes[0].rawValue);
            stopScan();
            return;
          }
        } catch {
          /* keep trying on transient detector errors */
        }
        if (scanActiveRef.current) requestAnimationFrame(tick);
      };
      requestAnimationFrame(tick);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not access the camera');
      setScanning(false);
    }
  };

  return (
    <div className="space-y-3">
      {scanSupported ? (
        scanning ? (
          <div className="space-y-2">
            <video
              ref={videoRef}
              className="w-full rounded-lg bg-slate-900 aspect-square object-cover"
              muted
              playsInline
            />
            <button
              onClick={stopScan}
              className="w-full bg-slate-100 hover:bg-slate-200 text-slate-700 text-sm font-medium py-2 px-4 rounded-lg"
            >
              Cancel scan
            </button>
          </div>
        ) : (
          <button
            onClick={startScan}
            className="w-full bg-emerald-500 hover:bg-emerald-600 text-white text-sm font-medium py-2 px-4 rounded-lg flex items-center justify-center gap-2"
          >
            <Camera className="w-4 h-4" /> Scan QR
          </button>
        )
      ) : (
        <p className="text-xs text-slate-500">
          Your browser can&apos;t scan QR codes in-page. Use your camera app to decode it,
          then paste it below.
        </p>
      )}

      {error && <p className="text-xs text-red-600">{error}</p>}

      <div>
        <label className="flex items-center gap-1.5 text-xs text-slate-500 mb-1">
          <Clipboard className="w-3.5 h-3.5" /> Or paste it
        </label>
        <textarea
          value={pasteBlob}
          onChange={(e) => setPasteBlob(e.target.value)}
          placeholder={pastePlaceholder}
          rows={2}
          className="w-full px-3 py-2 border border-slate-300 rounded-lg font-mono text-xs focus:outline-none focus:ring-2 focus:ring-emerald-500"
        />
      </div>
    </div>
  );
}
