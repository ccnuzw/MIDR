import { useEffect, useState } from 'react';
import { mediaApi } from '@/api/media';

function LyricsPreview({ id, label }: { id: string; label: string }) {
  const [text, setText] = useState<string>();
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    mediaApi.lyrics(id, AbortSignal.any([controller.signal, AbortSignal.timeout(15000)])).then(setText).catch(() => {
      if (!controller.signal.aborted) setFailed(true);
    });
    return () => controller.abort();
  }, [id]);

  if (failed) return <p className="field-error" role="alert">无法预览此歌词。</p>;
  if (text === undefined) return <p className="muted" role="status">正在读取歌词…</p>;
  return <pre className="media-preview media-lyrics" tabIndex={0} aria-label={label}>{text}</pre>;
}

export function MediaPreview({ id, mime, label, onError }: { id: string; mime?: string; label: string; onError: () => void }) {
  const src = mediaApi.content(id);
  if (mime === 'video/mp4') return <video className="media-preview" aria-label={label} src={src} controls playsInline preload="metadata" onError={onError} />;
  if (mime === 'audio/mpeg') return <audio className="media-preview" aria-label={label} src={src} controls onError={onError} />;
  if (mime === 'text/plain') return <LyricsPreview key={id} id={id} label={label} />;
  return <img className="media-preview" src={src} alt={label} onError={onError} />;
}
