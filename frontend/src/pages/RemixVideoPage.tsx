import { useCallback, useEffect, useRef, useState } from 'react';
import type { CSSProperties } from 'react';
import { Coins, Download, Film, HardDrive, Pause, Play, Plus, Square, Timer, Video, X } from 'lucide-react';
import { API_BASE, apiFetch } from './shared';

type DeduplicationLevel = 'off' | 'light' | 'medium' | 'strong';

const ACTIVE_REMIX_TASK_KEY = 'ai-ads-studio:active-remix-task';
const SELECTED_TTS_VOICE_KEY = 'ai-ads-studio:selected-tts-voice';
const VOICE_PREVIEW_TEXT = 'AdsVideo là nền tảng AI giúp tự động hóa quy trình tạo video quảng cáo chuyên nghiệp từ hình ảnh và thông tin sản phẩm, nhanh chóng, dễ dàng và tiết kiệm chi phí.';
const ACCEPTED_VIDEO_TYPES = ['mp4', 'mov', 'avi', 'mkv', 'webm'];
const ACCEPTED_AUDIO_TYPES = ['mp3', 'wav', 'm4a', 'aac', 'ogg', 'flac'];
const MAX_CUSTOM_VOICE_SIZE = 25 * 1024 * 1024;

interface OutputVideo {
  id: string;
  taskId: string;
  title: string;
  filename: string;
  url: string;
  duration: number;
  size: number;
  script?: string;
  createdAt: string;
}

interface RemixTaskResponse {
  id: string;
  status: string;
  progress: number;
  message: string;
  script?: string;
  scripts?: string[];
  outputVideos?: OutputVideo[];
}

interface VoiceOption {
  id: string;
  name: string;
  description: string;
  gender: string;
  style: string;
}

function formatFileSize(size: number) {
  return size < 1024 * 1024
    ? `${(size / 1024).toFixed(0)} KB`
    : `${(size / (1024 * 1024)).toFixed(1)} MB`;
}

function sourceFileKey(file: File) {
  return `${file.name}-${file.size}-${file.lastModified}`;
}

function formatDuration(seconds: number) {
  const rounded = Math.max(0, Math.round(seconds));
  return `${Math.floor(rounded / 60)}:${String(rounded % 60).padStart(2, '0')}`;
}

async function convertRecordingToWav(recording: Blob) {
  const audioContext = new AudioContext();
  try {
    const audio = await audioContext.decodeAudioData(await recording.arrayBuffer());
    const channelCount = audio.numberOfChannels;
    const frameCount = audio.length;
    const dataSize = frameCount * channelCount * 2;
    const wav = new ArrayBuffer(44 + dataSize);
    const view = new DataView(wav);
    const writeString = (offset: number, value: string) => {
      for (let index = 0; index < value.length; index += 1) {
        view.setUint8(offset + index, value.charCodeAt(index));
      }
    };

    writeString(0, 'RIFF');
    view.setUint32(4, 36 + dataSize, true);
    writeString(8, 'WAVE');
    writeString(12, 'fmt ');
    view.setUint32(16, 16, true);
    view.setUint16(20, 1, true);
    view.setUint16(22, channelCount, true);
    view.setUint32(24, audio.sampleRate, true);
    view.setUint32(28, audio.sampleRate * channelCount * 2, true);
    view.setUint16(32, channelCount * 2, true);
    view.setUint16(34, 16, true);
    writeString(36, 'data');
    view.setUint32(40, dataSize, true);

    const channels = Array.from({ length: channelCount }, (_, index) => audio.getChannelData(index));
    let offset = 44;
    for (let frame = 0; frame < frameCount; frame += 1) {
      for (let channel = 0; channel < channelCount; channel += 1) {
        const sample = Math.max(-1, Math.min(1, channels[channel][frame]));
        view.setInt16(offset, sample < 0 ? sample * 0x8000 : sample * 0x7fff, true);
        offset += 2;
      }
    }

    return new File([wav], `voice-sample-${Date.now()}.wav`, { type: 'audio/wav' });
  } finally {
    await audioContext.close();
  }
}

function resolutionLabel(height: number) {
  const standardHeights = [2160, 1440, 1080, 720, 640, 480, 360, 240];
  return `${standardHeights.find(value => height >= value) ?? 240}p`;
}

function SourceVideoRow({
  file,
  index,
  onRemove,
  onDurationChange,
}: {
  file: File;
  index: number;
  onRemove: () => void;
  onDurationChange: (key: string, duration: number) => void;
}) {
  const [thumbnail, setThumbnail] = useState('');
  const [videoDuration, setVideoDuration] = useState<number | null>(null);
  const [resolution, setResolution] = useState('');

  useEffect(() => {
    const video = document.createElement('video');
    const objectUrl = URL.createObjectURL(file);
    let active = true;

    const captureThumbnail = () => {
      if (!active || !video.videoWidth || !video.videoHeight) return;
      const canvas = document.createElement('canvas');
      const scale = Math.min(96 / video.videoWidth, 96 / video.videoHeight, 1);
      canvas.width = Math.max(1, Math.round(video.videoWidth * scale));
      canvas.height = Math.max(1, Math.round(video.videoHeight * scale));
      const context = canvas.getContext('2d');
      if (!context) return;
      context.drawImage(video, 0, 0, canvas.width, canvas.height);
      setThumbnail(canvas.toDataURL('image/jpeg', 0.75));
    };

    const handleMetadata = () => {
      if (!active) return;
      if (Number.isFinite(video.duration)) {
        setVideoDuration(video.duration);
        onDurationChange(sourceFileKey(file), video.duration);
      }
      if (video.videoHeight > 0) setResolution(resolutionLabel(video.videoHeight));
      if (video.duration > 0) video.currentTime = Math.min(0.1, video.duration / 2);
    };

    const handleError = () => {
      if (active) setResolution('—');
    };

    video.muted = true;
    video.preload = 'metadata';
    video.addEventListener('loadedmetadata', handleMetadata);
    video.addEventListener('seeked', captureThumbnail);
    video.addEventListener('loadeddata', captureThumbnail);
    video.addEventListener('error', handleError);
    video.src = objectUrl;
    video.load();

    return () => {
      active = false;
      video.pause();
      video.removeAttribute('src');
      video.load();
      video.removeEventListener('loadedmetadata', handleMetadata);
      video.removeEventListener('seeked', captureThumbnail);
      video.removeEventListener('loadeddata', captureThumbnail);
      video.removeEventListener('error', handleError);
      URL.revokeObjectURL(objectUrl);
    };
  }, [file, onDurationChange]);

  return (
    <div className="source-video-row flex min-h-[78px] min-w-0 items-center gap-3 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2">
      <div className="flex size-10 shrink-0 items-center justify-center overflow-hidden rounded-md border border-white/10 bg-[#111827]">
        {thumbnail ? (
          <img src={thumbnail} alt="" className="size-full object-contain" />
        ) : (
          <Film className="text-white/60" size={18} strokeWidth={1.8} aria-hidden="true" />
        )}
      </div>
      <div className="min-w-0 flex-1">
        <p className="truncate text-xs font-bold text-white/85">{file.name}</p>
        <p className="mt-1 text-[10px] text-white/40">
          Video {index + 1}{videoDuration === null ? '' : ` · ${formatDuration(videoDuration)}`}
        </p>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <span className="text-[11px] text-white/50">{formatFileSize(file.size)}</span>
        <span className="rounded bg-[#392D10] px-1.5 py-0.5 text-[10px] font-black text-[#FFE600]">
          {resolution || '…'}
        </span>
        <button
          type="button"
          aria-label={`Xóa ${file.name}`}
          onClick={onRemove}
          className="rounded px-1.5 py-1 text-sm font-bold text-white/35 hover:bg-[#FF3AF2]/15 hover:text-[#FF3AF2]"
        >
          <X size={14} strokeWidth={1.8} aria-hidden="true" />
        </button>
      </div>
    </div>
  );
}

function StepTitle({ number, children }: { number: number; children: React.ReactNode }) {
  return (
    <div className="mb-5 flex items-center gap-3">
      <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-[#C92327] text-xs font-semibold text-white">
        {number}
      </span>
      <h2 className="font-['Be Vietnam Pro'] text-sm font-semibold text-white sm:text-base">{children}</h2>
    </div>
  );
}

function Field({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <label className="block min-w-0">
      <span className="mb-2 block text-xs font-semibold text-white/75">{label}</span>
      {children}
      {hint && <span className="mt-1.5 block text-[11px] leading-relaxed text-white/40">{hint}</span>}
    </label>
  );
}

const inputClassName = 'create-input w-full rounded-lg border border-slate-300 bg-white px-3 py-2.5 text-sm font-medium text-slate-900 outline-none transition placeholder:text-slate-400 focus:border-[#C92327] focus:ring-2 focus:ring-[#C92327]/15';
const panelClassName = 'create-panel rounded-2xl border border-slate-200 bg-white p-5 sm:p-6';

export default function RemixVideoPage({
  accountId,
  onNavigateToBilling,
  onBalanceChange,
}: {
  accountId: string;
  onNavigateToBilling?: () => void;
  onBalanceChange?: (balance: { tokensAvailable: number }) => void;
}) {
  const activeTaskStorageKey = `${ACTIVE_REMIX_TASK_KEY}:${accountId}`;
  const selectedVoiceStorageKey = `${SELECTED_TTS_VOICE_KEY}:${accountId}`;
  const fileInputRef = useRef<HTMLInputElement>(null);
  const backgroundMusicInputRef = useRef<HTMLInputElement>(null);
  const customVoiceInputRef = useRef<HTMLInputElement>(null);
  const voiceRecorderRef = useRef<MediaRecorder | null>(null);
  const voiceRecordingStreamRef = useRef<MediaStream | null>(null);
  const voiceRecordingChunksRef = useRef<Blob[]>([]);
  const voiceRecordingStartRef = useRef(0);
  const voiceRecordingTimerRef = useRef<number | null>(null);
  const shouldSaveVoiceRecordingRef = useRef(false);
  const recordedVoiceAudioRef = useRef<HTMLAudioElement | null>(null);
  const [videos, setVideos] = useState<File[]>([]);
  const [backgroundMusic, setBackgroundMusic] = useState<File | null>(null);
  const [videoDurations, setVideoDurations] = useState<Record<string, number>>({});
  const [isDragging, setIsDragging] = useState(false);
  const [outputCount, setOutputCount] = useState(5);
  const [duration, setDuration] = useState(30);
  const [cutSensitivity, setCutSensitivity] = useState('medium');
  const [remixMode, setRemixMode] = useState('standard');
  const [deduplication, setDeduplication] = useState<DeduplicationLevel>('off');
  const [replaceVoice, setReplaceVoice] = useState(true);
  const [followSubtitles, setFollowSubtitles] = useState(false);
  const [subtitlePosition, setSubtitlePosition] = useState('bottom');
  const [subtitleStyle, setSubtitleStyle] = useState('white_yellow');
  const [productDescription, setProductDescription] = useState('');
  const [scriptStyle, setScriptStyle] = useState('professional');
  const [voice, setVoice] = useState('');
  const [voices, setVoices] = useState<VoiceOption[]>([]);
  const [customVoiceConsent, setCustomVoiceConsent] = useState(false);
  const [isUploadingCustomVoice, setIsUploadingCustomVoice] = useState(false);
  const [isStartingVoiceRecording, setIsStartingVoiceRecording] = useState(false);
  const [isRecordingVoice, setIsRecordingVoice] = useState(false);
  const [recordingElapsed, setRecordingElapsed] = useState(0);
  const [pendingVoiceSample, setPendingVoiceSample] = useState<File | null>(null);
  const [pendingVoiceName, setPendingVoiceName] = useState('');
  const [pendingVoicePreviewURL, setPendingVoicePreviewURL] = useState('');
  const [isPlayingRecordedVoice, setIsPlayingRecordedVoice] = useState(false);
  const [isEditingCustomVoiceName, setIsEditingCustomVoiceName] = useState(false);
  const [customVoiceNameDraft, setCustomVoiceNameDraft] = useState('');
  const [isSavingCustomVoiceName, setIsSavingCustomVoiceName] = useState(false);
  const [speechRate, setSpeechRate] = useState(0.8);
  const [notice, setNotice] = useState('');
  const [insufficientTokens, setInsufficientTokens] = useState(false);
  const [isSpeaking, setIsSpeaking] = useState(false);
  const previewAudioRef = useRef<HTMLAudioElement | null>(null);
  const previewRequestRef = useRef<AbortController | null>(null);
  const refreshTokenBalance = useCallback(async () => {
    try {
      const response = await apiFetch('/api/billing/summary');
      if (!response.ok) throw new Error(`Không thể tải số dư token (HTTP ${response.status})`);
      const payload = await response.json() as { data?: { balance?: { tokensAvailable?: number } } };
      const tokensAvailable = payload.data?.balance?.tokensAvailable;
      if (typeof tokensAvailable !== 'number') throw new Error('Dữ liệu số dư token không hợp lệ.');
      onBalanceChange?.({ tokensAvailable });
    } catch (error) {
      console.error('Could not refresh token balance after task completion:', error);
    }
  }, [onBalanceChange]);

  useEffect(() => () => {
    shouldSaveVoiceRecordingRef.current = false;
    if (voiceRecordingTimerRef.current !== null) {
      window.clearInterval(voiceRecordingTimerRef.current);
    }
    const recorder = voiceRecorderRef.current;
    if (recorder && recorder.state !== 'inactive') {
      recorder.ondataavailable = null;
      recorder.onstop = null;
      recorder.onerror = null;
      recorder.stop();
    }
    voiceRecordingStreamRef.current?.getTracks().forEach(track => track.stop());
  }, []);

  useEffect(() => {
    if (!pendingVoiceSample) {
      setPendingVoicePreviewURL('');
      setIsPlayingRecordedVoice(false);
      return;
    }

    const previewURL = URL.createObjectURL(pendingVoiceSample);
    setPendingVoicePreviewURL(previewURL);
    return () => {
      recordedVoiceAudioRef.current?.pause();
      URL.revokeObjectURL(previewURL);
    };
  }, [pendingVoiceSample]);

  // Backend Task State
  const [currentTask, setCurrentTask] = useState<RemixTaskResponse | null>(null);
  const [outputVideos, setOutputVideos] = useState<OutputVideo[]>([]);
  const [selectedOutputVideo, setSelectedOutputVideo] = useState<OutputVideo | null>(null);
  const previewCloseButtonRef = useRef<HTMLButtonElement>(null);
  const [outputTaskId, setOutputTaskId] = useState<string | null>(null);
  const [activeTaskId, setActiveTaskId] = useState<string | null>(() => window.localStorage.getItem(activeTaskStorageKey));
  const [isProcessing, setIsProcessing] = useState(() => Boolean(window.localStorage.getItem(activeTaskStorageKey)));

  useEffect(() => {
    if (!selectedOutputVideo) return;

    const previousFocus = document.activeElement instanceof HTMLElement
      ? document.activeElement
      : null;
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setSelectedOutputVideo(null);
    };

    window.addEventListener('keydown', handleKeyDown);
    previewCloseButtonRef.current?.focus();
    return () => {
      window.removeEventListener('keydown', handleKeyDown);
      if (previousFocus?.isConnected) previousFocus.focus();
    };
  }, [selectedOutputVideo]);

  const handleDurationChange = useCallback((key: string, videoDuration: number) => {
    setVideoDurations(current => current[key] === videoDuration
      ? current
      : { ...current, [key]: videoDuration });
  }, []);
  const totalSourceDuration = videos.reduce(
    (total, file) => total + (videoDurations[sourceFileKey(file)] ?? 0),
    0,
  );
  const totalSourceSize = videos.reduce((total, file) => total + file.size, 0);

  useEffect(() => {
    let isActive = true;
    apiFetch('/api/tts/voices')
      .then(async response => {
        if (!response.ok) throw new Error((await response.text()) || `HTTP ${response.status}`);
        return response.json();
      })
      .then(result => {
        if (!isActive || !Array.isArray(result.data)) return;
        setVoices(result.data);
        const savedVoice = window.localStorage.getItem(selectedVoiceStorageKey);
        const selectedVoice = result.data.find((option: VoiceOption) => option.id === savedVoice);
        setVoice(selectedVoice?.id ?? result.data[0]?.id ?? '');
        if (result.data.length === 0) setNotice('Chưa có giọng đọc tiếng Việt miễn phí khả dụng.');
      })
      .catch(error => {
        if (isActive) setNotice(`Không tải được danh sách giọng đọc: ${error instanceof Error ? error.message : 'Lỗi kết nối backend'}`);
      });
    return () => {
      isActive = false;
      previewRequestRef.current?.abort();
      previewAudioRef.current?.pause();
    };
  }, [selectedVoiceStorageKey]);

  useEffect(() => {
    if (voice) window.localStorage.setItem(selectedVoiceStorageKey, voice);
  }, [selectedVoiceStorageKey, voice]);

  useEffect(() => {
    if (!activeTaskId) return;

    let isActive = true;
    let timeoutId: number | undefined;

    const stopTracking = () => {
      window.localStorage.removeItem(activeTaskStorageKey);
      setActiveTaskId(null);
      setIsProcessing(false);
    };

    const pollTask = async () => {
      try {
        const response = await apiFetch(`/api/remix/tasks/${encodeURIComponent(activeTaskId)}`);
        if (response.status === 404) {
          const outputsResponse = await apiFetch('/api/videos');
          if (!outputsResponse.ok) throw new Error(`Không tải được video đã tạo (HTTP ${outputsResponse.status})`);
          const outputsJson = await outputsResponse.json();
          const restoredOutputs: OutputVideo[] = Array.isArray(outputsJson.data)
            ? outputsJson.data.filter((video: OutputVideo) => video.taskId === activeTaskId)
            : [];

          if (isActive && restoredOutputs.length > 0) {
            setOutputVideos(restoredOutputs);
            setOutputTaskId(activeTaskId);
            setNotice('Tiến trình đã hoàn tất trước đó. Đã khôi phục video đầu ra từ thư viện.');
          } else if (isActive) {
            setNotice('Không tìm thấy tiến trình đang chạy trên backend. Hãy kiểm tra thư viện video đã tạo.');
          }
          if (isActive) {
            stopTracking();
            void refreshTokenBalance();
          }
          return;
        }
        if (!response.ok) throw new Error(`Không đọc được tiến trình (HTTP ${response.status})`);

        const result = await response.json();
        const task: RemixTaskResponse | undefined = result.data;
        if (!task?.id || task.id !== activeTaskId) throw new Error('Backend trả về trạng thái tiến trình không hợp lệ.');
        if (!isActive) return;

        setCurrentTask(task);
        setNotice(task.message);
        if (task.status === 'completed') {
          setOutputVideos(task.outputVideos ?? []);
          setOutputTaskId(task.id);
          stopTracking();
          void refreshTokenBalance();
          return;
        }
        if (task.status === 'failed') {
          stopTracking();
          void refreshTokenBalance();
          return;
        }
      } catch (error) {
        if (isActive) {
          setNotice(`Đang chờ kết nối lại để theo dõi tiến trình: ${error instanceof Error ? error.message : 'Lỗi kết nối backend'}`);
        }
      }

      if (isActive) timeoutId = window.setTimeout(pollTask, 1200);
    };

    void pollTask();
    return () => {
      isActive = false;
      if (timeoutId !== undefined) window.clearTimeout(timeoutId);
    };
  }, [activeTaskId, activeTaskStorageKey, refreshTokenBalance]);

  function addVideos(incomingFiles: FileList | File[]) {
    const incoming = Array.from(incomingFiles);
    const validFiles = incoming.filter(file => {
      const extension = file.name.split('.').pop()?.toLowerCase();
      return extension && ACCEPTED_VIDEO_TYPES.includes(extension);
    });
    const rejectedCount = incoming.length - validFiles.length;

    setVideos(current => {
      const nextFiles = [...current];
      for (const file of validFiles) {
        const alreadyAdded = nextFiles.some(existing =>
          existing.name === file.name && existing.size === file.size && existing.lastModified === file.lastModified,
        );
        if (!alreadyAdded) nextFiles.push(file);
      }
      return nextFiles;
    });

    if (rejectedCount > 0) {
      setNotice(`Đã bỏ qua ${rejectedCount} tệp không đúng định dạng. Hỗ trợ MP4, MOV, AVI, MKV và WEBM.`);
    } else if (validFiles.length > 0) {
      setNotice('');
    }
  }

  function handleFileSelection(event: React.ChangeEvent<HTMLInputElement>) {
    if (event.currentTarget.files) addVideos(event.currentTarget.files);
    event.currentTarget.value = '';
  }

  function handleBackgroundMusicSelection(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0];
    event.currentTarget.value = '';
    if (!file) return;

    const extension = file.name.split('.').pop()?.toLowerCase();
    if (!extension || !ACCEPTED_AUDIO_TYPES.includes(extension)) {
      setNotice('Định dạng nhạc nền không được hỗ trợ. Hãy chọn MP3, WAV, M4A, AAC, OGG hoặc FLAC.');
      return;
    }
    if (file.size > 100 * 1024 * 1024) {
      setNotice('Tệp nhạc nền vượt quá giới hạn 100 MB.');
      return;
    }
    setBackgroundMusic(file);
    setNotice('');
  }

  async function uploadCustomVoiceFile(file: File, displayName: string) {
    if (!file) return false;
    if (!customVoiceConsent) {
      setNotice('Vui lòng xác nhận bạn sở hữu hoặc được phép sử dụng mẫu giọng này.');
      return false;
    }
    if (!displayName.trim()) {
      setNotice('Vui lòng đặt tên cho giọng đọc.');
      return false;
    }

    const extension = file.name.split('.').pop()?.toLowerCase();
    if (!extension || !ACCEPTED_AUDIO_TYPES.includes(extension)) {
      setNotice('Định dạng mẫu giọng không được hỗ trợ. Hãy chọn WAV, MP3, M4A, AAC, OGG hoặc FLAC.');
      return false;
    }
    if (file.size > MAX_CUSTOM_VOICE_SIZE) {
      setNotice('Mẫu giọng vượt quá giới hạn 25 MB.');
      return false;
    }

    setIsUploadingCustomVoice(true);
    setNotice('Đang lưu mẫu giọng trên máy...');
    try {
      const formData = new FormData();
      formData.append('file', file);
      formData.append('consent', 'true');
      formData.append('name', displayName.trim());
      const response = await apiFetch('/api/tts/voices/custom', {
        method: 'POST',
        body: formData,
      });
      if (!response.ok) {
        throw new Error((await response.text()) || `HTTP ${response.status}`);
      }
      const result = await response.json();
      const customVoice: VoiceOption | undefined = result.data;
      if (!customVoice?.id?.startsWith('custom-')) {
        throw new Error('Backend không trả về mã giọng tùy chỉnh hợp lệ.');
      }
      setVoices(current => [...current.filter(option => option.id !== customVoice.id), customVoice]);
      setVoice(customVoice.id);
      setNotice('Đã lưu mẫu giọng cục bộ. Hãy nghe thử trước khi tạo video.');
      return true;
    } catch (error) {
      setNotice(`Không thể thêm mẫu giọng: ${error instanceof Error ? error.message : 'Lỗi không xác định'}`);
      return false;
    } finally {
      setIsUploadingCustomVoice(false);
    }
  }

  async function usePendingVoiceSample() {
    if (!pendingVoiceSample) return;
    if (await uploadCustomVoiceFile(pendingVoiceSample, pendingVoiceName)) {
      setPendingVoiceSample(null);
      setPendingVoiceName('');
    }
  }

  async function toggleRecordedVoicePlayback() {
    const audio = recordedVoiceAudioRef.current;
    if (!audio) return;
    if (!audio.paused) {
      audio.pause();
      audio.currentTime = 0;
      setIsPlayingRecordedVoice(false);
      return;
    }

    audio.currentTime = 0;
    try {
      await audio.play();
      setIsPlayingRecordedVoice(true);
    } catch (error) {
      setNotice(`Không thể phát lại bản thu: ${error instanceof Error ? error.message : 'Lỗi phát âm thanh'}`);
    }
  }

  function handleCustomVoiceSelection(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0];
    event.currentTarget.value = '';
    if (!file) return;
    if (!customVoiceConsent) {
      setNotice('Vui lòng xác nhận bạn sở hữu hoặc được phép sử dụng mẫu giọng này.');
      return;
    }
    const extension = file.name.split('.').pop()?.toLowerCase();
    if (!extension || !ACCEPTED_AUDIO_TYPES.includes(extension)) {
      setNotice('Định dạng mẫu giọng không được hỗ trợ. Hãy chọn WAV, MP3, M4A, AAC, OGG hoặc FLAC.');
      return;
    }
    if (file.size > MAX_CUSTOM_VOICE_SIZE) {
      setNotice('Mẫu giọng vượt quá giới hạn 25 MB.');
      return;
    }
    setPendingVoiceSample(file);
    setPendingVoiceName(file.name.replace(/\.[^.]+$/, '').slice(0, 60));
    setNotice('Đã chọn file mẫu. Hãy nghe lại trước khi dùng làm giọng đọc.');
  }

  async function startVoiceRecording() {
    if (isStartingVoiceRecording || isRecordingVoice || isUploadingCustomVoice) return;
    if (!customVoiceConsent) {
      setNotice('Vui lòng xác nhận bạn sở hữu hoặc được phép sử dụng mẫu giọng này.');
      return;
    }
    if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === 'undefined') {
      setNotice('Trình duyệt này không hỗ trợ thu âm trực tiếp. Hãy tải lên tệp mẫu giọng.');
      return;
    }

    setIsStartingVoiceRecording(true);
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      voiceRecordingStreamRef.current = stream;
      voiceRecordingChunksRef.current = [];
      shouldSaveVoiceRecordingRef.current = true;

      const mimeType = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/ogg;codecs=opus']
        .find(type => MediaRecorder.isTypeSupported(type));
      const recorder = mimeType ? new MediaRecorder(stream, { mimeType }) : new MediaRecorder(stream);
      voiceRecorderRef.current = recorder;
      voiceRecordingStartRef.current = Date.now();
      setRecordingElapsed(0);

      recorder.ondataavailable = event => {
        if (event.data.size > 0) voiceRecordingChunksRef.current.push(event.data);
      };
      recorder.onstop = () => {
        const elapsed = (Date.now() - voiceRecordingStartRef.current) / 1000;
        voiceRecordingStreamRef.current?.getTracks().forEach(track => track.stop());
        voiceRecordingStreamRef.current = null;
        voiceRecorderRef.current = null;
        if (voiceRecordingTimerRef.current !== null) {
          window.clearInterval(voiceRecordingTimerRef.current);
          voiceRecordingTimerRef.current = null;
        }
        setIsRecordingVoice(false);

        if (!shouldSaveVoiceRecordingRef.current) {
          shouldSaveVoiceRecordingRef.current = false;
          setNotice('Đã hủy bản thu âm.');
          return;
        }
        shouldSaveVoiceRecordingRef.current = false;
        if (elapsed < 3 || elapsed > 8) {
          setNotice('Bản thu cần dài từ 3 đến 8 giây. Hãy thử thu lại.');
          return;
        }

        const recording = new Blob(voiceRecordingChunksRef.current, { type: recorder.mimeType });
        setIsUploadingCustomVoice(true);
        setNotice('Đang xử lý bản thu âm...');
        void convertRecordingToWav(recording)
          .then(file => {
            setPendingVoiceSample(file);
            setPendingVoiceName('Giọng thu âm');
            setNotice('Bản thu đã sẵn sàng. Hãy nghe lại trước khi dùng làm giọng đọc.');
          })
          .catch(error => {
            setNotice(`Không thể xử lý bản thu âm: ${error instanceof Error ? error.message : 'Lỗi không xác định'}`);
          })
          .finally(() => setIsUploadingCustomVoice(false));
      };
      recorder.onerror = () => {
        shouldSaveVoiceRecordingRef.current = false;
        recorder.ondataavailable = null;
        recorder.onstop = null;
        if (recorder.state !== 'inactive') recorder.stop();
        voiceRecordingStreamRef.current?.getTracks().forEach(track => track.stop());
        voiceRecordingStreamRef.current = null;
        voiceRecorderRef.current = null;
        if (voiceRecordingTimerRef.current !== null) {
          window.clearInterval(voiceRecordingTimerRef.current);
          voiceRecordingTimerRef.current = null;
        }
        setIsRecordingVoice(false);
        setNotice('Đã xảy ra lỗi khi thu âm. Hãy kiểm tra microphone rồi thử lại.');
      };
      recorder.start();
      setIsRecordingVoice(true);
      setNotice('Đang thu âm. Hãy nói tự nhiên; bản thu sẽ tự dừng sau 8 giây.');
      voiceRecordingTimerRef.current = window.setInterval(() => {
        const elapsed = (Date.now() - voiceRecordingStartRef.current) / 1000;
        setRecordingElapsed(Math.min(elapsed, 8));
        if (elapsed >= 7.5 && recorder.state === 'recording') recorder.stop();
      }, 100);
    } catch (error) {
      voiceRecordingStreamRef.current?.getTracks().forEach(track => track.stop());
      voiceRecordingStreamRef.current = null;
      setNotice(`Không thể truy cập microphone: ${error instanceof Error ? error.message : 'Hãy kiểm tra quyền microphone.'}`);
    } finally {
      setIsStartingVoiceRecording(false);
    }
  }

  function stopVoiceRecording(save: boolean) {
    const recorder = voiceRecorderRef.current;
    if (!recorder || recorder.state !== 'recording') return;
    shouldSaveVoiceRecordingRef.current = save;
    if (save && (Date.now() - voiceRecordingStartRef.current) / 1000 < 3) {
      setNotice('Hãy thu ít nhất 3 giây trước khi lưu mẫu.');
      return;
    }
    recorder.stop();
  }

  async function deleteCustomVoice(voiceID: string) {
    try {
      const response = await apiFetch(`/api/tts/voices/custom/${encodeURIComponent(voiceID)}`, {
        method: 'DELETE',
      });
      if (!response.ok) {
        throw new Error((await response.text()) || `HTTP ${response.status}`);
      }
      setVoices(current => current.filter(option => option.id !== voiceID));
      setVoice(current => current === voiceID
        ? voices.find(option => !option.id.startsWith('custom-'))?.id ?? ''
        : current);
      setNotice('Đã xóa mẫu giọng khỏi thiết bị.');
    } catch (error) {
      setNotice(`Không thể xóa mẫu giọng: ${error instanceof Error ? error.message : 'Lỗi không xác định'}`);
    }
  }

  async function saveCustomVoiceName() {
    const name = customVoiceNameDraft.trim();
    if (!voice.startsWith('custom-') || !name) {
      setNotice('Vui lòng nhập tên cho giọng đọc.');
      return;
    }

    setIsSavingCustomVoiceName(true);
    try {
      const response = await apiFetch(`/api/tts/voices/custom/${encodeURIComponent(voice)}/name`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name }),
      });
      if (!response.ok) {
        throw new Error((await response.text()) || `HTTP ${response.status}`);
      }
      const result = await response.json();
      const updatedVoice: VoiceOption | undefined = result.data;
      if (updatedVoice?.id !== voice || updatedVoice.name !== name) {
        throw new Error('Backend không trả về tên giọng đã cập nhật hợp lệ.');
      }
      setVoices(current => current.map(option => option.id === voice ? updatedVoice : option));
      setIsEditingCustomVoiceName(false);
      setNotice('Đã cập nhật tên giọng đọc.');
    } catch (error) {
      setNotice(`Không thể cập nhật tên giọng: ${error instanceof Error ? error.message : 'Lỗi không xác định'}`);
    } finally {
      setIsSavingCustomVoiceName(false);
    }
  }

  function handleDrop(event: React.DragEvent<HTMLDivElement>) {
    event.preventDefault();
    setIsDragging(false);
    addVideos(event.dataTransfer.files);
  }

  async function previewVoice() {
    if (isSpeaking) {
      previewRequestRef.current?.abort();
      previewRequestRef.current = null;
      previewAudioRef.current?.pause();
      if (previewAudioRef.current) previewAudioRef.current.currentTime = 0;
      previewAudioRef.current = null;
      setIsSpeaking(false);
      setNotice('Đã dừng nghe thử giọng đọc.');
      return;
    }

    const controller = new AbortController();
    previewRequestRef.current = controller;
    setIsSpeaking(true);
    setNotice(voice.startsWith('custom-')
      ? 'Đang tạo bản nghe thử giọng của bạn; lần đầu có thể tải mô hình về máy.'
      : 'Đang tạo bản nghe thử giọng đọc tiếng Việt.');
    try {
      const res = await apiFetch('/api/tts/preview', {
        method: 'POST',
        signal: controller.signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          text: VOICE_PREVIEW_TEXT,
          style: scriptStyle,
          voice,
          rate: speechRate,
          duration,
        }),
      });
      if (!res.ok) {
        throw new Error((await res.text()) || `HTTP ${res.status}`);
      }
      const result = await res.json();
      if (controller.signal.aborted) return;
      if (!result.data?.audioUrl) throw new Error('Backend không trả về audio preview.');
      previewAudioRef.current?.pause();
      const audio = new Audio();
      audio.crossOrigin = 'use-credentials';
      audio.src = `${API_BASE}${result.data.audioUrl}`;
      previewAudioRef.current = audio;
      audio.onended = () => {
        if (previewAudioRef.current === audio) {
          previewAudioRef.current = null;
          previewRequestRef.current = null;
          setIsSpeaking(false);
        }
      };
      audio.onerror = () => {
        if (previewAudioRef.current === audio) {
          previewAudioRef.current = null;
          previewRequestRef.current = null;
          setIsSpeaking(false);
          setNotice('Không phát được bản nghe thử.');
        }
      };
      await audio.play();
      if (controller.signal.aborted) {
        audio.pause();
        return;
      }
      setNotice('Đang phát bản nghe thử giọng đọc tiếng Việt.');
    } catch (error) {
      if (!controller.signal.aborted) {
        setIsSpeaking(false);
        setNotice(`Không thể tạo giọng đọc thử: ${error instanceof Error ? error.message : 'Lỗi không xác định'}`);
      }
    } finally {
      if (previewRequestRef.current === controller && !previewAudioRef.current) {
        previewRequestRef.current = null;
        setIsSpeaking(false);
      }
    }
  }

  async function startRemix() {
    if (videos.length < 2) {
      setNotice('Vui lòng chọn ít nhất 2 video đầu vào trước khi bắt đầu.');
      return;
    }

    setIsProcessing(true);
    setInsufficientTokens(false);
    setNotice('Đang kết nối dịch vụ và tải lên video nguồn...');
    setCurrentTask(null);
    setOutputVideos([]);
    setOutputTaskId(null);

    try {
      // Step 1: Upload Videos
      const formData = new FormData();
      videos.forEach(file => formData.append('files', file));

      const uploadRes = await apiFetch('/api/upload', {
        method: 'POST',
        body: formData,
      });

      let uploadedVideoIds: string[] = [];
      if (uploadRes.ok) {
        const uploadData = await uploadRes.json();
        uploadedVideoIds = uploadData.data ? uploadData.data.map((v: { id: string }) => v.id) : [];
      }

      let backgroundMusicId = '';
      if (backgroundMusic) {
        setNotice('Đang tải tệp nhạc nền...');
        const musicFormData = new FormData();
        musicFormData.append('file', backgroundMusic);
        const musicUploadRes = await apiFetch('/api/upload/background-music', {
          method: 'POST',
          body: musicFormData,
        });
        if (!musicUploadRes.ok) {
          throw new Error((await musicUploadRes.text()) || `Không thể tải nhạc nền (HTTP ${musicUploadRes.status})`);
        }
        const musicUploadData = await musicUploadRes.json();
        backgroundMusicId = musicUploadData.data?.id ?? '';
        if (!backgroundMusicId) throw new Error('Backend không trả về mã tệp nhạc nền.');
      }

      // Step 2: Create Remix Task
      const taskRes = await apiFetch('/api/remix/tasks', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          videoIds: uploadedVideoIds,
          outputCount,
          duration,
          cutSensitivity,
          remixMode,
          deduplication,
          replaceVoice,
          followSubtitles,
          subtitlePosition,
          subtitleStyle,
          productDescription,
          scriptStyle,
          voice,
          speechRate,
          backgroundMusicId,
        }),
      });

      if (!taskRes.ok) {
        if (taskRes.status === 402) {
          setIsProcessing(false);
          setInsufficientTokens(true);
          setNotice(`Số token khả dụng không đủ. Mỗi video cần 1 token; bạn cần ít nhất ${outputCount} token để tạo ${outputCount} video. Hãy mua thêm token để tiếp tục.`);
          return;
        }
        throw new Error((await taskRes.text()) || `Không thể tạo tiến trình xử lý video (HTTP ${taskRes.status})`);
      }

      const taskJson = await taskRes.json();
      const task: RemixTaskResponse | undefined = taskJson.data;
      if (!task?.id) throw new Error('Backend không trả về mã tiến trình remix.');
      window.localStorage.setItem(activeTaskStorageKey, task.id);
      setCurrentTask(task);
      setActiveTaskId(task.id);

    } catch (error) {
      setIsProcessing(false);
      setNotice(`Lỗi: ${error instanceof Error ? error.message : 'Chưa thể kết nối tới dịch vụ xử lý'}`);
    }
  }

  return (
    <div className="create-video-page space-y-8 pb-8 text-white">
      <div>
        <div className="mb-1 text-xs font-bold uppercase tracking-widest text-[#00F5D4]">
          <span className="inline-flex items-center gap-2">
            <Film size={16} strokeWidth={1.8} aria-hidden="true" />
            Video Editor
          </span>
        </div>
        <h1 className="font-['Be Vietnam Pro'] text-3xl font-black leading-tight">
          Tạo <span className="gradient-text">video</span>
        </h1>
      </div>

      <section className={panelClassName}>
        <StepTitle number={1}>Chọn video đầu vào</StepTitle>
        <input ref={fileInputRef} type="file" accept="video/mp4,video/quicktime,video/x-msvideo,video/x-matroska,video/webm,.mp4,.mov,.avi,.mkv,.webm" multiple className="sr-only" onChange={handleFileSelection} />
        <div
          role="button"
          tabIndex={0}
          onClick={() => fileInputRef.current?.click()}
          onKeyDown={event => { if (event.key === 'Enter' || event.key === ' ') fileInputRef.current?.click(); }}
          onDragOver={event => { event.preventDefault(); setIsDragging(true); }}
          onDragLeave={event => { if (!event.currentTarget.contains(event.relatedTarget as Node)) setIsDragging(false); }}
          onDrop={handleDrop}
          className={`create-dropzone flex min-h-36 cursor-pointer flex-col items-center justify-center rounded-xl border border-dashed px-4 py-6 text-center transition ${isDragging ? 'is-dragging border-[#C92327] bg-red-50' : 'border-slate-300 bg-slate-50 hover:border-[#C92327]'}`}
        >
          <Video className="mb-2 text-[#C92327]" size={30} strokeWidth={1.6} aria-hidden="true" />
          <p className="text-sm font-medium text-white/70">Kéo thả video vào đây hoặc <span className="font-semibold text-[#C92327]">click để chọn file</span></p>
          <p className="mt-1 text-[11px] text-white/40">MP4, MOV, AVI, MKV, WEBM · cần tối thiểu 2 video</p>
        </div>
        {videos.length > 0 && (
          <div className="mt-4">
            <p className="mb-2 text-xs font-bold text-white/75">
              {videos.length} video
              <span className="font-normal text-white/40">
                {' '}· {Math.round(totalSourceDuration)} giây phim gốc · {formatFileSize(totalSourceSize)}
              </span>
            </p>
            <div className="max-h-64 space-y-1.5 overflow-y-auto rounded-xl pr-1">
            {videos.map((video, index) => (
              <SourceVideoRow
                key={sourceFileKey(video)}
                file={video}
                index={index}
                onRemove={() => setVideos(current => current.filter((_, fileIndex) => fileIndex !== index))}
                onDurationChange={handleDurationChange}
              />
            ))}
            </div>
            <div className="mt-2">
            <button type="button" onClick={() => fileInputRef.current?.click()} className="inline-flex items-center gap-1.5 text-xs font-black uppercase tracking-widest text-[#00F5D4] hover:text-[#FFE600]"><Plus size={14} strokeWidth={2} aria-hidden="true" />Thêm video</button>
            </div>
          </div>
        )}
      </section>

      <section className={panelClassName}>
        <StepTitle number={2}>Cài đặt video</StepTitle>
        <div className="grid grid-cols-1 gap-x-4 gap-y-5 sm:grid-cols-2 xl:grid-cols-4">
          <Field label="Số lượng video đầu ra" hint="Số video mới cần tạo (1-50)">
            <input className={inputClassName} type="number" min={1} max={50} value={outputCount} onChange={event => setOutputCount(Math.min(50, Math.max(1, Number(event.target.value) || 1)))} />
          </Field>
          <Field label="Thời lượng tối đa (giây)" hint="Ghép clip tuần tự; nếu tổng nguồn ngắn hơn, video giữ nguyên thời lượng thực.">
            <input
              className={inputClassName}
              type="number"
              min={10}
              max={60}
              step={1}
              value={duration}
              onChange={event => {
                const value = event.currentTarget.valueAsNumber;
                if (Number.isFinite(value)) setDuration(Math.min(60, value));
              }}
              onBlur={event => {
                const value = event.currentTarget.valueAsNumber;
                if (Number.isFinite(value)) setDuration(Math.min(60, Math.max(10, Math.round(value))));
                else setDuration(current => Math.min(60, Math.max(10, current)));
              }}
            />
          </Field>
          <Field label="Độ nhạy cắt cảnh" hint="Tốc độ chuyển cảnh của video">
            <select className={inputClassName} value={cutSensitivity} onChange={event => setCutSensitivity(event.target.value)}>
              <option value="high">Cao — cảnh ngắn 2,5-5 giây, nhịp nhanh</option>
              <option value="medium">Trung bình(khuyên dùng) — máy tự chọn</option>
              <option value="low">Thấp — cảnh dài 8-14 giây, mượt</option>
            </select>
          </Field>
          <Field label="Chế độ Remix">
            <select className={inputClassName} value={remixMode} onChange={event => setRemixMode(event.target.value)}>
              <option value="standard">Tiêu chuẩn — Cắt ghép bình thường</option>
              <option value="exclude_faces">Thông minh — Cắt bỏ cảnh có mặt người</option>
              <option value="product_zoom">Thông minh — Zoom cận sản phẩm, bỏ phần mặt</option>
            </select>
          </Field>
        </div>

        <div className="mt-6">
          <p className="text-sm font-semibold text-white/80">Chống trùng trên nền tảng</p>
          <p className="mt-1 text-[11px] text-white/45">Mỗi video chỉnh khác nhau một chút để nền tảng khó coi hai video là một bản.</p>
          <div className="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4" role="group" aria-label="Mức độ chống trùng">
            {([
              ['off', 'Tắt'],
              ['light', 'Nhẹ'],
              ['medium', 'Vừa'],
              ['strong', 'Mạnh'],
            ] as [DeduplicationLevel, string][]).map(([value, label]) => (
              <button
                key={value}
                type="button"
                aria-pressed={deduplication === value}
                onClick={() => setDeduplication(value)}
                className={`rounded-lg border px-3 py-2 text-sm font-medium transition ${
                  deduplication === value
                    ? "border-[#C92327] bg-red-50 text-[#C92327]"
                    : "border-slate-200 bg-white text-white/60 hover:bg-slate-50"
                }`}
              >
                {label}
              </button>
            ))}
          </div>
          <p className="mt-2 text-[11px] text-white/40">{deduplication === 'off' ? 'Giữ nguyên hình ảnh gốc, không chỉnh gì.' : `Đang chọn mức ${deduplication === 'light' ? 'nhẹ' : deduplication === 'medium' ? 'vừa' : 'mạnh'} để tạo khác biệt giữa các video.`}</p>
          <p className="mt-1 text-[11px] text-white/40">Backend so sánh khung hình với video đã tạo và thử tối đa 5 biến thể. Nếu vẫn tương tự, hệ thống chọn bản khác biệt nhất và cảnh báo.</p>
        </div>

        <div className="mt-5 space-y-3 border-t-2 border-dashed border-[#7B2FFF]/50 pt-4">
          <label className="flex cursor-pointer items-start gap-2.5">
            <input type="checkbox" checked={replaceVoice} onChange={event => { const enabled = event.target.checked; setReplaceVoice(enabled); if (!enabled) setFollowSubtitles(false); }} className="mt-0.5 size-4 accent-[#C92327]" />
            <span><span className="block text-sm font-medium text-white/80">Thay âm thanh video bằng giọng đọc quảng cáo</span><span className="mt-1 block text-[11px] leading-relaxed text-white/40">Tạo lời thoại tiếng Việt và ghép vào video với thời lượng phù hợp.</span></span>
          </label>
          <label className="flex cursor-pointer items-start gap-2.5">
            <input type="checkbox" checked={followSubtitles} disabled={!replaceVoice} onChange={event => setFollowSubtitles(event.target.checked)} className="mt-0.5 size-4 accent-[#C92327] disabled:cursor-not-allowed disabled:opacity-50" />
            <span><span className="block text-sm font-medium text-white/80">Phụ đề chạy theo lời giọng đọc</span><span className="mt-1 block text-[11px] leading-relaxed text-white/40">Ước lượng thời điểm từng tiếng từ kịch bản rồi tô sáng theo giọng đọc. Cần bật giọng đọc thay thế.</span></span>
          </label>
          {followSubtitles && replaceVoice && (
            <div className="grid gap-3 rounded-2xl border-2 border-[#FF3AF2]/40 bg-[#0D0D1A]/50 p-3 sm:grid-cols-2">
              <Field label="Vị trí phụ đề">
                <select className={inputClassName} value={subtitlePosition} onChange={event => setSubtitlePosition(event.target.value)}>
                  <option value="bottom">Chữ phía dưới (trên giỏ hàng)</option>
                  <option value="top">Chữ phía trên (dưới ô tìm kiếm)</option>
                </select>
              </Field>
              <Field label="Kiểu màu phụ đề">
                <select className={inputClassName} value={subtitleStyle} onChange={event => setSubtitleStyle(event.target.value)}>
                  <option value="white_yellow">Trắng - vàng (đang đọc sáng vàng)</option>
                  <option value="white_gray">Trắng - xám (chưa đọc màu xám)</option>
                </select>
              </Field>
            </div>
          )}
        </div>
      </section>

      <section className={`${panelClassName} ${!replaceVoice ? 'opacity-60' : ''}`}>
        <StepTitle number={3}>AI Voice - Giọng đọc quảng cáo</StepTitle>
        <div className="mb-5 rounded-2xl border-2 border-dashed border-[#00F5D4]/50 bg-[#0D0D1A]/60 px-4 py-3 text-xs leading-relaxed text-white/60">
          <span className="font-semibold text-white/80">Cách hoạt động:</span> Hệ thống tạo lời quảng cáo từ thông tin sản phẩm, đọc thành giọng tiếng Việt và căn chỉnh theo thời lượng video. <span className="font-semibold text-white/80">Để trống nếu chỉ muốn cắt ghép video.</span>
        </div>
        {!replaceVoice && <p className="mb-4 text-xs font-bold text-[#FF6B35]">Đã tắt giọng đọc thay thế trong cài đặt video.</p>}
        <Field label="Mô tả sản phẩm (càng chi tiết càng tốt)" hint="Dùng thông tin bạn cung cấp để tạo lời quảng cáo phù hợp.">
          <textarea disabled={!replaceVoice} rows={5} value={productDescription} onChange={event => setProductDescription(event.target.value)} placeholder="VD: Dép nữ quai ngang bản to D07, chất liệu da tổng hợp cao cấp, đế chống trơn, có 2 màu đen và kem, giá 199.000 đồng, mua 2 tặng 1, phù hợp đi làm đi chơi, sản phẩm bán chạy nhất shop..." className={`${inputClassName} min-h-32 resize-y leading-relaxed disabled:cursor-not-allowed`} />
        </Field>
        <div className="mt-5 grid gap-5 sm:grid-cols-2">
          <Field label="Phong cách kịch bản">
            <select disabled={!replaceVoice} className={`${inputClassName} disabled:cursor-not-allowed`} value={scriptStyle} onChange={event => setScriptStyle(event.target.value)}>
              <option value="professional">Tiêu chuẩn — Giọng quảng cáo chuyên nghiệp</option>
              <option value="adam_drama">Phong cách Adam — Vui nhộn, drama, xưng anh/chồng</option>
              <option value="adam_viral">Adam Viral — Adam + cảm thán mạnh (Trời má, Đậu xanh...)</option>
              <option value="dan_da">Dân Dã Gần Gũi — Giọng miền quê chân chất, mộc mạc</option>
            </select>
          </Field>
          <Field label="Giọng đọc">
            <div className="flex gap-2">
              <select disabled={!replaceVoice || voices.length === 0} className={`${inputClassName} min-w-0 flex-1 disabled:cursor-not-allowed`} value={voice} onChange={event => { setVoice(event.target.value); setIsEditingCustomVoiceName(false); }}>
                {voices.length === 0 && <option value="">Chưa tải được giọng đọc tiếng Việt</option>}
                {voices.map(option => (
                  <option key={option.id} value={option.id}>{option.name}{option.gender ? ` — ${option.gender}` : ''}</option>
                ))}
              </select>
              <button type="button" disabled={!replaceVoice} onClick={previewVoice} aria-pressed={isSpeaking} className="inline-flex shrink-0 items-center gap-1.5 rounded-full border-2 border-[#FF6B35] bg-[#0D0D1A]/70 px-4 text-xs font-black uppercase tracking-wide text-[#FF6B35] transition hover:bg-[#FF6B35] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-50">{isSpeaking ? <Pause size={13} aria-hidden="true" /> : <Play size={13} aria-hidden="true" />}{isSpeaking ? 'Dừng' : 'Nghe thử'}</button>
            </div>
            <span className="mt-1.5 block text-[11px] text-white/40">Chọn giọng đọc và bấm để nghe thử.</span>
          </Field>
        </div>
        {voice.startsWith('custom-') && (
          <div className="mt-4 rounded-2xl border border-[#FFE600]/30 bg-[#0D0D1A]/50 p-4">
            <p className="text-xs font-black uppercase tracking-wide text-[#FFE600]">Mẫu giọng gốc</p>
            <p className="mt-1 text-[11px] text-white/50">Nghe file bạn đã tải lên hoặc thu âm để so sánh với giọng TTS ở trên.</p>
            <audio
              key={voice}
              controls
              crossOrigin="use-credentials"
              preload="metadata"
              src={`${API_BASE}/api/tts/voices/custom/${encodeURIComponent(voice)}/sample`}
              onError={() => setNotice('Không thể phát file mẫu gốc của giọng này. Hãy thử chọn lại giọng hoặc tải lại mẫu.')}
              className="mt-3 w-full"
            />
          </div>
        )}
        <div className="mt-5 rounded-2xl border border-[#00F5D4]/30 bg-[#0D0D1A]/50 p-4">
          <p className="text-xs font-black uppercase tracking-wide text-[#00F5D4]">Dùng giọng của tôi</p>
          <p className="mt-1 text-[11px] leading-relaxed text-white/50">
            Thu âm trực tiếp dài 3–8 giây hoặc tải file mẫu dài 3–30 giây, ưu tiên giọng nói rõ và ít tạp âm. File tải lên sẽ được chuyển sang WAV mono trước khi xử lý.
          </p>
          <label className="mt-3 flex cursor-pointer items-start gap-2 text-[11px] leading-relaxed text-white/70">
            <input
              type="checkbox"
              checked={customVoiceConsent}
              disabled={!replaceVoice || isProcessing || isStartingVoiceRecording || isRecordingVoice || isUploadingCustomVoice || Boolean(pendingVoiceSample)}
              onChange={event => setCustomVoiceConsent(event.target.checked)}
              className="mt-0.5 size-4 shrink-0 accent-[#00F5D4] disabled:cursor-not-allowed"
            />
            <span>Tôi sở hữu giọng này hoặc đã được chủ giọng đồng ý sử dụng.</span>
          </label>
          <input
            ref={customVoiceInputRef}
            type="file"
            accept={ACCEPTED_AUDIO_TYPES.map(type => `.${type}`).join(',')}
            onChange={handleCustomVoiceSelection}
            className="hidden"
          />
          <div className="mt-3 flex flex-wrap gap-2">
            {!isRecordingVoice ? (
              <button
                type="button"
                disabled={!replaceVoice || isProcessing || isStartingVoiceRecording || isUploadingCustomVoice || Boolean(pendingVoiceSample) || !customVoiceConsent}
                onClick={() => void startVoiceRecording()}
                className="rounded-full border border-[#FF6B35]/70 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-[#FF6B35] transition hover:bg-[#FF6B35] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-40"
              >
                {isStartingVoiceRecording ? 'Đang kết nối microphone...' : '● Thu âm bằng microphone'}
              </button>
            ) : (
              <>
                <button
                  type="button"
                  disabled={recordingElapsed < 3}
                  onClick={() => stopVoiceRecording(true)}
                  className="rounded-full border border-[#FF6B35]/70 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-[#FF6B35] transition hover:bg-[#FF6B35] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-40"
                >
                  <span className="inline-flex items-center gap-1.5">
                    <Square size={12} aria-hidden="true" />
                    Dừng và lưu ({recordingElapsed.toFixed(1)}s)
                  </span>
                </button>
                <button
                  type="button"
                  onClick={() => stopVoiceRecording(false)}
                  className="rounded-full border border-white/30 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-white/60 transition hover:border-white hover:text-white"
                >
                  Hủy thu âm
                </button>
              </>
            )}
            <button
              type="button"
              disabled={!replaceVoice || isProcessing || isUploadingCustomVoice || isStartingVoiceRecording || isRecordingVoice || Boolean(pendingVoiceSample) || !customVoiceConsent}
              onClick={() => customVoiceInputRef.current?.click()}
              className="rounded-full border border-[#00F5D4]/60 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-[#00F5D4] transition hover:bg-[#00F5D4] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-40"
            >
              {isUploadingCustomVoice ? 'Đang xử lý mẫu...' : '＋ Thêm mẫu giọng'}
            </button>
            {voice.startsWith('custom-') && (
              <>
                <button
                  type="button"
                  disabled={isProcessing || isUploadingCustomVoice || isRecordingVoice || Boolean(pendingVoiceSample) || isSavingCustomVoiceName}
                  onClick={() => {
                    setCustomVoiceNameDraft(voices.find(option => option.id === voice)?.name ?? '');
                    setIsEditingCustomVoiceName(true);
                  }}
                  className="rounded-full border border-[#FFE600]/60 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-[#FFE600] transition hover:bg-[#FFE600] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-40"
                >
                  Đổi tên
                </button>
                <button
                  type="button"
                  disabled={isProcessing || isUploadingCustomVoice || isRecordingVoice || Boolean(pendingVoiceSample) || isSavingCustomVoiceName}
                  onClick={() => void deleteCustomVoice(voice)}
                  className="rounded-full border border-[#FF6B35]/60 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-[#FF6B35] transition hover:bg-[#FF6B35] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-40"
                >
                  Xóa mẫu đang chọn
                </button>
              </>
            )}
          </div>
          {voice.startsWith('custom-') && isEditingCustomVoiceName && (
            <div className="mt-3 rounded-xl border border-[#FFE600]/30 bg-[#080B14]/70 p-3">
              <label className="block text-[11px] font-bold text-white/70">
                Tên giọng mới
                <input
                  type="text"
                  autoFocus
                  maxLength={60}
                  value={customVoiceNameDraft}
                  onChange={event => setCustomVoiceNameDraft(event.target.value)}
                  onKeyDown={event => {
                    if (event.key === 'Enter') void saveCustomVoiceName();
                    if (event.key === 'Escape') setIsEditingCustomVoiceName(false);
                  }}
                  className={`${inputClassName} mt-1 py-2 text-xs`}
                />
              </label>
              <div className="mt-2 flex flex-wrap gap-2">
                <button
                  type="button"
                  disabled={isSavingCustomVoiceName || !customVoiceNameDraft.trim()}
                  onClick={() => void saveCustomVoiceName()}
                  className="rounded-full border border-[#00F5D4]/70 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-[#00F5D4] transition hover:bg-[#00F5D4] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-40"
                >
                  {isSavingCustomVoiceName ? 'Đang lưu...' : 'Lưu tên'}
                </button>
                <button
                  type="button"
                  disabled={isSavingCustomVoiceName}
                  onClick={() => setIsEditingCustomVoiceName(false)}
                  className="rounded-full border border-white/30 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-white/60 transition hover:border-white hover:text-white disabled:cursor-not-allowed disabled:opacity-40"
                >
                  Hủy
                </button>
              </div>
            </div>
          )}
          {isRecordingVoice && (
            <p role="status" aria-live="polite" className="mt-2 text-[11px] font-bold text-[#FF6B35]">
              ● Đang thu âm — tối đa 8 giây. Thu ít nhất 3 giây để lưu.
            </p>
          )}
          {pendingVoiceSample && (
            <div className="mt-3 rounded-xl border border-[#FFE600]/40 bg-[#080B14]/70 p-3">
              <audio
                ref={recordedVoiceAudioRef}
                src={pendingVoicePreviewURL}
                onEnded={() => setIsPlayingRecordedVoice(false)}
                className="hidden"
              />
              <p className="break-all text-[11px] font-bold text-white/75">
                Mẫu đã sẵn sàng: {pendingVoiceSample.name} — nghe lại trước khi sử dụng.
              </p>
              <label className="mt-3 block text-[11px] font-bold text-white/70">
                Tên giọng đọc
                <input
                  type="text"
                  required
                  maxLength={60}
                  value={pendingVoiceName}
                  onChange={event => setPendingVoiceName(event.target.value)}
                  placeholder="Ví dụ: Giọng quảng cáo của tôi"
                  className={`${inputClassName} mt-1 py-2 text-xs`}
                />
              </label>
              <div className="mt-2 flex flex-wrap gap-2">
                <button
                  type="button"
                  disabled={!pendingVoicePreviewURL || isUploadingCustomVoice}
                  onClick={() => void toggleRecordedVoicePlayback()}
                  className="rounded-full border border-[#FFE600]/70 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-[#FFE600] transition hover:bg-[#FFE600] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-40"
                >
                  <span className="inline-flex items-center gap-1.5">
                    {isPlayingRecordedVoice ? <Pause size={13} aria-hidden="true" /> : <Play size={13} aria-hidden="true" />}
                    {isPlayingRecordedVoice ? 'Dừng nghe' : 'Nghe thử file'}
                  </span>
                </button>
                <button
                  type="button"
                  disabled={isUploadingCustomVoice || !pendingVoiceName.trim()}
                  onClick={() => void usePendingVoiceSample()}
                  className="rounded-full border border-[#00F5D4]/70 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-[#00F5D4] transition hover:bg-[#00F5D4] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-40"
                >
                  {isUploadingCustomVoice ? 'Đang lưu mẫu...' : 'Dùng file này'}
                </button>
                <button
                  type="button"
                  disabled={isUploadingCustomVoice}
                  onClick={() => { setPendingVoiceSample(null); setPendingVoiceName(''); }}
                  className="rounded-full border border-white/30 px-4 py-2 text-[11px] font-black uppercase tracking-wide text-white/60 transition hover:border-white hover:text-white disabled:cursor-not-allowed disabled:opacity-40"
                >
                  Bỏ mẫu
                </button>
              </div>
            </div>
          )}
          <p className="mt-2 text-[10px] text-white/35">Hỗ trợ WAV, MP3, M4A, AAC, OGG, FLAC — tối đa 25 MB. File tải lên cần dài từ 3 đến 30 giây.</p>
        </div>
        <p className="mt-3 text-[11px] font-bold text-[#FFE600]">
          Kịch bản được ước lượng độ dài theo video {duration} giây ở mức {speechRate.toFixed(1)}x; audio sẽ được căn lại sau khi tạo.
        </p>
        <div className="mt-5">
          <div className="mb-2 flex items-center justify-between text-xs font-black uppercase tracking-wide text-[#00F5D4]"><label htmlFor="speech-rate">Tốc độ đọc: {speechRate.toFixed(1)}x</label><span className="text-white/40">0.7x - 1.3x</span></div>
          <input
            id="speech-rate"
            disabled={!replaceVoice}
            type="range"
            min={0.7}
            max={1.3}
            step={0.1}
            value={speechRate}
            onChange={event => setSpeechRate(Number(event.target.value))}
            style={{ "--range-progress": `${((speechRate - 0.7) / 0.6) * 100}%` } as CSSProperties}
            className="speech-rate-slider w-full cursor-pointer disabled:cursor-not-allowed"
          />
          <div className="mt-1 flex justify-between text-[10px] text-white/40"><span>0.7 = chậm rãi</span><span>0.8 = khuyến nghị · 1.0 = tiêu chuẩn</span><span>1.3 = nhanh</span></div>
        </div>
      </section>

      <section className={panelClassName}>
        <StepTitle number={4}>Nhạc nền</StepTitle>
        <p className="mb-4 text-xs leading-relaxed text-white/60">
          Thêm nhạc nền tùy chọn. Nhạc sẽ tự lặp theo thời lượng video và được trộn nhỏ cùng giọng đọc hoặc âm thanh gốc.
        </p>
        <input
          ref={backgroundMusicInputRef}
          type="file"
          accept={ACCEPTED_AUDIO_TYPES.map(type => `.${type}`).join(',')}
          onChange={handleBackgroundMusicSelection}
          className="hidden"
        />
        <div className="flex flex-wrap items-center gap-3">
          <button
            type="button"
            disabled={isProcessing}
            onClick={() => backgroundMusicInputRef.current?.click()}
            className="rounded-full border-2 border-[#00F5D4] bg-[#0D0D1A]/70 px-5 py-2.5 text-xs font-black uppercase tracking-wide text-[#00F5D4] transition hover:bg-[#00F5D4] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-50"
          >
            {backgroundMusic ? 'Chọn tệp nhạc khác' : '＋ Thêm tệp nhạc'}
          </button>
          {backgroundMusic && (
            <div className="flex min-w-0 items-center gap-3 rounded-xl border border-white/10 bg-[#0D0D1A]/60 px-3 py-2">
              <span className="min-w-0 truncate text-xs font-bold text-white">{backgroundMusic.name}</span>
              <span className="shrink-0 text-[11px] text-white/40">{formatFileSize(backgroundMusic.size)}</span>
              <button
                type="button"
                disabled={isProcessing}
                onClick={() => setBackgroundMusic(null)}
                aria-label="Xóa tệp nhạc nền"
                className="shrink-0 text-xs font-black text-[#FF6B35] hover:text-white disabled:cursor-not-allowed disabled:opacity-50"
              >
                Xóa
              </button>
            </div>
          )}
        </div>
        <p className="mt-2 text-[11px] text-white/40">Hỗ trợ MP3, WAV, M4A, AAC, OGG, FLAC — tối đa 100 MB.</p>
      </section>

      <section className={panelClassName}>
        <StepTitle number={5}>Xử lý</StepTitle>
        <div className="flex flex-wrap gap-2.5">
          <button type="button" disabled={videos.length < 2 || isProcessing} onClick={startRemix} className="inline-flex items-center gap-2 rounded-full border-4 border-[#FFE600] bg-gradient-to-r from-[#FF3AF2] via-[#7B2FFF] to-[#00F5D4] px-6 py-3 text-xs font-black uppercase tracking-widest text-white transition hover:scale-105 disabled:cursor-not-allowed disabled:opacity-40">
            <Play size={14} aria-hidden="true" />
            {isProcessing ? 'Đang xử lý video...' : 'Bắt đầu tạo video'}
          </button>
          <button type="button" disabled={isProcessing} onClick={() => { setVideos([]); setProductDescription(''); setNotice(''); setCurrentTask(null); setOutputVideos([]); setOutputTaskId(null); }} className="inline-flex items-center gap-2 rounded-full border-4 border-dashed border-[#00F5D4] bg-[#0D0D1A]/50 px-5 py-3 text-xs font-black uppercase tracking-widest text-[#00F5D4] transition hover:bg-[#00F5D4] hover:text-[#0D0D1A] disabled:cursor-not-allowed disabled:opacity-40"><Plus size={14} strokeWidth={2} aria-hidden="true" />Tạo video mới</button>
        </div>

        {/* Live Progress Indicator */}
        {currentTask && (
          <div className="mt-5 rounded-2xl border-2 border-[#00F5D4] bg-[#0D0D1A]/80 p-4">
            <div className="flex items-center justify-between text-xs font-black uppercase tracking-wide text-[#00F5D4]">
              <span>Tiến trình xử lý: {currentTask.progress}%</span>
              <span>Trạng thái: {currentTask.status}</span>
            </div>
            <div
              className="task-progress-track mt-2 h-3 w-full overflow-hidden rounded-full"
              role="progressbar"
              aria-label="Tiến trình xử lý"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={Math.min(100, Math.max(0, currentTask.progress))}
            >
              <div
                className="task-progress-fill h-full rounded-full transition-all duration-300"
                style={{ width: `${Math.min(100, Math.max(0, currentTask.progress))}%` }}
              />
            </div>
            <p className="mt-2 text-xs text-white/70">{currentTask.message}</p>
            {(currentTask.scripts?.length || currentTask.script) && (
              <div className="mt-3 border-t border-dashed border-[#00F5D4]/30 pt-3">
                <p className="text-[10px] font-black uppercase tracking-widest text-[#FFE600]">Kịch bản quảng cáo ({currentTask.scripts?.length ?? 1})</p>
                <div className="mt-2 space-y-2">
                  {(currentTask.scripts ?? [currentTask.script!]).map((script, index) => (
                    <details key={`${index}-${script.slice(0, 20)}`} className="rounded-xl border border-white/10 bg-white/[0.03] p-2">
                      <summary className="cursor-pointer text-[11px] font-bold text-[#00F5D4]">Video {index + 1} — kịch bản riêng</summary>
                      <p className="mt-2 text-xs leading-relaxed text-white/80">{script}</p>
                    </details>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}

        {notice && !currentTask && (
          <div
            role={insufficientTokens ? 'alert' : 'status'}
            className={`mt-4 flex flex-wrap items-center justify-between gap-3 rounded-2xl border px-4 py-3 text-xs font-bold leading-relaxed ${
              insufficientTokens
                ? 'border-[#FF6B35]/60 bg-[#FF6B35]/10 text-[#FFB08E]'
                : 'border-[#00F5D4]/60 bg-[#00F5D4]/10 text-[#00F5D4]'
            }`}
          >
            <p className="min-w-0 flex-1">{notice}</p>
            {insufficientTokens && onNavigateToBilling && (
              <button
                type="button"
                onClick={onNavigateToBilling}
                className="inline-flex shrink-0 items-center gap-2 rounded-lg bg-[#C92327] px-3.5 py-2.5 text-xs font-bold text-white transition hover:bg-[#a91d21]"
              >
                <Coins size={15} aria-hidden="true" />
                Mua thêm token
              </button>
            )}
          </div>
        )}

        {/* Generated Output Videos */}
        {outputVideos.length > 0 && (
          <div className="mt-6 border-t-2 border-dashed border-[#00F5D4]/40 pt-5">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h3 className="inline-flex items-center gap-2 font-['Be Vietnam Pro'] text-base font-black uppercase text-[#FFE600]"><Film size={16} strokeWidth={1.8} aria-hidden="true" />Video đã tạo ({outputVideos.length})</h3>
                <p className="mt-1 text-xs text-white/50">Xem trước, tải riêng từng video hoặc tải toàn bộ dưới dạng ZIP.</p>
              </div>
              {outputTaskId && (
                <a
                  href={`${API_BASE}/api/remix/tasks/${encodeURIComponent(outputTaskId)}/download`}
                  download
                  className="rounded-full border-2 border-[#FFE600] bg-[#FFE600]/10 px-4 py-2 text-xs font-black uppercase tracking-widest text-[#FFE600] transition hover:bg-[#FFE600] hover:text-[#0D0D1A]"
                >
                  <span className="inline-flex items-center gap-1.5">
                    <Download size={14} strokeWidth={1.8} aria-hidden="true" />
                    Tải tất cả (.zip)
                  </span>
                </a>
              )}
            </div>
            <div className="mt-4 grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {outputVideos.map((video, idx) => (
                <article key={video.id} className="overflow-hidden rounded-2xl border-2 border-[#FF3AF2]/60 bg-[#0D0D1A]/90">
                  <button
                    type="button"
                    onClick={() => setSelectedOutputVideo(video)}
                    aria-label={`Xem video ${video.title || video.filename}`}
                    className="video-thumbnail relative block aspect-video w-full overflow-hidden bg-black text-left focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[#C92327]"
                  >
                    <video
                      src={`${API_BASE}${video.url}`}
                      crossOrigin="use-credentials"
                      muted
                      playsInline
                      preload="metadata"
                      className="video-thumbnail-media size-full object-cover"
                    />
                    <span className="video-thumbnail-overlay pointer-events-none absolute inset-0 flex items-center justify-center">
                      <span className="video-thumbnail-play flex size-11 items-center justify-center rounded-full bg-white/90 text-[#C92327] shadow-lg">
                        <Play size={19} fill="currentColor" aria-hidden="true" />
                      </span>
                    </span>
                    <span className="video-duration-badge absolute bottom-2 right-2 rounded bg-black/70 px-1.5 py-0.5 text-[10px] font-bold text-white">
                      {video.duration}s
                    </span>
                  </button>
                  <div className="p-3">
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0">
                        <p className="truncate text-xs font-black text-white">{video.title || `Video Remix #${idx + 1}`}</p>
                        <p className="mt-1 truncate text-[10px] text-white/50">{video.filename}</p>
                      </div>
                      <span className="shrink-0 rounded-full border border-[#00F5D4]/60 bg-[#00F5D4]/10 px-2 py-1 text-[9px] font-black uppercase text-[#00F5D4]">Đã tạo</span>
                    </div>
                    <div className="mt-3 flex items-center justify-between text-[10px] font-bold text-white/50">
                      <span className="inline-flex items-center gap-1">
                        <Timer size={12} aria-hidden="true" />
                        {video.duration}s
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <HardDrive size={12} aria-hidden="true" />
                        {formatFileSize(video.size)}
                      </span>
                    </div>
                    {video.script && (
                      <details className="mt-3 rounded-xl border border-white/10 bg-white/[0.03] p-2">
                        <summary className="cursor-pointer text-[10px] font-bold text-[#FFE600]">Xem kịch bản riêng của video</summary>
                        <p className="mt-2 text-[11px] leading-relaxed text-white/75">{video.script}</p>
                      </details>
                    )}
                    <a
                      href={`${API_BASE}/api/videos/${encodeURIComponent(video.id)}/download`}
                      download={video.filename}
                      className="mt-3 block rounded-xl border-2 border-[#00F5D4] bg-[#00F5D4]/10 px-3 py-2 text-center text-[10px] font-black uppercase tracking-widest text-[#00F5D4] transition hover:bg-[#00F5D4] hover:text-[#0D0D1A]"
                    >
                      <span className="inline-flex items-center justify-center gap-1.5">
                        <Download size={13} aria-hidden="true" />
                        Tải video
                      </span>
                    </a>
                  </div>
                </article>
              ))}
            </div>
          </div>
        )}

        {selectedOutputVideo && (
          <div
            className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
            onMouseDown={event => {
              if (event.target === event.currentTarget) setSelectedOutputVideo(null);
            }}
          >
            <section
              role="dialog"
              aria-modal="true"
              aria-labelledby="create-video-preview-title"
              className="flex max-h-[94vh] w-full max-w-5xl flex-col overflow-hidden rounded-2xl border border-white/15 bg-[#2D1B4E] text-white shadow-2xl"
            >
              <header className="flex items-center justify-between gap-4 border-b border-white/10 px-4 py-3 sm:px-5">
                <div className="min-w-0">
                  <h2 id="create-video-preview-title" className="truncate font-['Be Vietnam Pro'] text-sm font-bold sm:text-base">
                    {selectedOutputVideo.title || selectedOutputVideo.filename}
                  </h2>
                  <p className="mt-0.5 truncate text-xs text-white/50">{selectedOutputVideo.filename}</p>
                </div>
                <button
                  ref={previewCloseButtonRef}
                  type="button"
                  onClick={() => setSelectedOutputVideo(null)}
                  aria-label="Đóng cửa sổ xem video"
                  className="flex size-9 shrink-0 items-center justify-center rounded-full border border-white/15 text-white/70 transition hover:bg-white/10 hover:text-white"
                >
                  <X size={18} aria-hidden="true" />
                </button>
              </header>
              <div className="flex min-h-0 flex-1 items-center justify-center overflow-auto bg-black/30 p-3 sm:p-5">
                <video
                  key={selectedOutputVideo.id}
                  src={`${API_BASE}${selectedOutputVideo.url}`}
                  crossOrigin="use-credentials"
                  controls
                  autoPlay
                  playsInline
                  className="h-auto max-h-[76vh] max-w-full rounded-lg bg-black"
                />
              </div>
            </section>
          </div>
        )}
      </section>
    </div>
  );
}
