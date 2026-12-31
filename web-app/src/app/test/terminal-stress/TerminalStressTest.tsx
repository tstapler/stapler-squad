'use client';
// analytics-exempt

import React, { useEffect, useRef, useState, useCallback } from 'react';
import { vars } from '@/styles/theme.css';
import type {
  TestConfig,
  GeneratorFrame,
  RenderMetrics} from '@/lib/test-generators';
import {
  TEST_PRESETS,
  createGenerator,
} from '@/lib/test-generators';
// Static top-level imports, loaded only once this module's own chunk is pulled in by the
// lazyComponent() boundary in page.tsx (matching XtermTerminal.tsx's pattern). The previous
// `typeof window !== 'undefined'` + require() guard let this page's static import of
// @xterm/xterm's CSS side-effect module land in the route's own chunk, which Bun's bundler
// then failed to wire up correctly (ReferenceError: __commonJS is not defined) -- see
// project_plans/web-app-bun-build/research/spike-results.md, "### 9".
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebglAddon } from '@xterm/addon-webgl';
import '@xterm/xterm/css/xterm.css';

// Test status
type TestStatus = 'idle' | 'running' | 'completed' | 'failed';

// Preset keys
type PresetKey = keyof typeof TEST_PRESETS;

/**
 * Terminal Stress Test Page
 * Tests terminal streaming performance under high-volume data conditions
 */
export function TerminalStressTest() {
  const terminalRef = useRef<HTMLDivElement>(null);
  const [terminal, setTerminal] = useState<Terminal | null>(null);
  const [fitAddon, setFitAddon] = useState<FitAddon | null>(null);
  const [rendererType, setRendererType] = useState<'webgl' | 'canvas' | 'unknown'>('unknown');

  // Test state
  const [status, setStatus] = useState<TestStatus>('idle');
  const [selectedPreset, setSelectedPreset] = useState<PresetKey>('ASCII_30FPS');
  const [customConfig, setCustomConfig] = useState<TestConfig | null>(null);

  // Metrics
  const [renderMetrics, setRenderMetrics] = useState<RenderMetrics>({
    framesRendered: 0,
    frameTimes: [],
    avgFrameTime: 0,
    p95FrameTime: 0,
    p99FrameTime: 0,
    maxFrameTime: 0,
    memoryUsage: [],
    peakMemory: 0,
    memoryGrowthRate: 0,
  });
  const [progress, setProgress] = useState({
    elapsed: 0,
    framesGenerated: 0,
    bytesGenerated: 0,
    linesProcessed: 0,
  });

  // Refs for test control
  const abortControllerRef = useRef<AbortController | null>(null);
  const flushProgressRef = useRef<(() => void) | null>(null);
  const frameTimesRef = useRef<number[]>([]);
  const lastFrameTimeRef = useRef<number>(0);
  const metricsRef = useRef(renderMetrics);

  // Update metrics ref
  useEffect(() => {
    metricsRef.current = renderMetrics;
  }, [renderMetrics]);

  // Initialize terminal
  useEffect(() => {
    if (!terminalRef.current) return;

    const term = new Terminal({
      cols: 80,
      rows: 24,
      scrollback: 10000,
      theme: {
        background: '#1e1e1e',
        foreground: '#d4d4d4',
        cursor: '#d4d4d4',
      },
      allowProposedApi: true,
    });

    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(terminalRef.current);
    fit.fit();

    // Try to load WebGL addon for hardware-accelerated rendering
    let webglLoaded = false;
    try {
      const webgl = new WebglAddon();
      webgl.onContextLoss(() => {
        console.warn('WebGL context lost, falling back to canvas');
        webgl.dispose();
        setRendererType('canvas');
      });
      term.loadAddon(webgl);
      webglLoaded = true;
      setRendererType('webgl');
      console.log('WebGL renderer loaded successfully');
    } catch (e) {
      console.warn('WebGL addon failed to load, using canvas renderer:', e);
      setRendererType('canvas');
    }

    setTerminal(term);
    setFitAddon(fit);

    // Expose for Playwright testing
    (window as any).stressTestTerminal = term;
    (window as any).stressTestMetrics = metricsRef;
    (window as any).stressTestRendererType = webglLoaded ? 'webgl' : 'canvas';

    // Handle resize
    const resizeObserver = new ResizeObserver(() => {
      fit.fit();
    });
    resizeObserver.observe(terminalRef.current);

    return () => {
      abortControllerRef.current?.abort();
      resizeObserver.disconnect();
      term.dispose();
    };
  }, []);

  // Calculate percentile
  const percentile = useCallback((arr: number[], p: number): number => {
    if (arr.length === 0) return 0;
    const sorted = [...arr].sort((a, b) => a - b);
    const index = Math.ceil((p / 100) * sorted.length) - 1;
    return sorted[Math.max(0, index)];
  }, []);

  // Update render metrics
  const updateMetrics = useCallback(() => {
    const frameTimes = frameTimesRef.current;
    if (frameTimes.length === 0) return;

    const avg = frameTimes.reduce((a, b) => a + b, 0) / frameTimes.length;
    const p95 = percentile(frameTimes, 95);
    const p99 = percentile(frameTimes, 99);
    const max = Math.max(...frameTimes);

    // Memory tracking (Chrome only)
    let memoryUsage: number[] = metricsRef.current.memoryUsage;
    let peakMemory = metricsRef.current.peakMemory;
    let memoryGrowthRate = metricsRef.current.memoryGrowthRate;

    if ((performance as any).memory) {
      const currentMemory = (performance as any).memory.usedJSHeapSize;
      memoryUsage = [...memoryUsage, currentMemory];
      peakMemory = Math.max(peakMemory, currentMemory);

      // Calculate growth rate (bytes/sec) over last 10 samples
      if (memoryUsage.length >= 10) {
        const recent = memoryUsage.slice(-10);
        const growth = recent[recent.length - 1] - recent[0];
        // Assuming ~1 sample per 100ms
        memoryGrowthRate = growth / (10 * 0.1);
      }
    }

    setRenderMetrics({
      framesRendered: frameTimes.length,
      frameTimes: [...frameTimes],
      avgFrameTime: avg,
      p95FrameTime: p95,
      p99FrameTime: p99,
      maxFrameTime: max,
      memoryUsage,
      peakMemory,
      memoryGrowthRate,
    });
  }, [percentile]);

  // Handle frame received
  const handleFrame = useCallback((frame: GeneratorFrame, onParsed?: () => void) => {
    if (!terminal) return;

    const now = performance.now();
    if (lastFrameTimeRef.current > 0) {
      const frameTime = now - lastFrameTimeRef.current;
      frameTimesRef.current.push(frameTime);

      // Keep last 1000 frame times
      if (frameTimesRef.current.length > 1000) {
        frameTimesRef.current = frameTimesRef.current.slice(-1000);
      }
    }
    lastFrameTimeRef.current = now;

    // Write frame to terminal
    terminal.write(frame.content, onParsed);

    // Update metrics periodically
    if (frameTimesRef.current.length % 10 === 0) {
      updateMetrics();
    }
  }, [terminal, updateMetrics]);

  // Start test
  const startTest = useCallback(async () => {
    if (!terminal || status === 'running') return;

    // Reset state
    setStatus('running');
    frameTimesRef.current = [];
    lastFrameTimeRef.current = 0;
    setProgress({ elapsed: 0, framesGenerated: 0, bytesGenerated: 0, linesProcessed: 0 });
    setRenderMetrics({
      framesRendered: 0,
      frameTimes: [],
      avgFrameTime: 0,
      p95FrameTime: 0,
      p99FrameTime: 0,
      maxFrameTime: 0,
      memoryUsage: [],
      peakMemory: 0,
      memoryGrowthRate: 0,
    });

    // Clear terminal
    terminal.clear();

    // The loop holds its own signal: stopTest nulls the ref, so reading through it would never stop.
    const controller = new AbortController();
    abortControllerRef.current = controller;
    const { signal } = controller;

    // Get config
    const config = customConfig || TEST_PRESETS[selectedPreset];

    // Create generator
    const generator = createGenerator(config);
    const startTime = performance.now();
    const durationMs = config.duration * 1000;
    const targetIntervalMs = 1000 / config.rate;

    // A log flood owes rate*duration lines however often requestAnimationFrame fires: each tick writes the backlog.
    const scheduledLines = config.type === 'log-flood' ? config.rate * config.duration : 0;
    let emittedLines = 0;
    let linesProcessed = 0;

    // Track last frame time for throttling
    let lastRenderTime = 0;
    let totalBytesGenerated = 0;

    const publishProgress = (elapsed: number) =>
      setProgress({
        elapsed,
        framesGenerated: generator.getSequence(),
        bytesGenerated: totalBytesGenerated,
        linesProcessed,
      });

    flushProgressRef.current = () => publishProgress(performance.now() - startTime);

    // Use requestAnimationFrame for proper vsync and frame timing
    const runLoop = (currentTime: number) => {
      // stopTest/resetTest already set status and metrics.
      if (signal.aborted) return;

      const elapsed = currentTime - startTime;
      const emit = (batchSize: number) => {
        const frame = generator.nextFrame(batchSize);
        // Counted from the chunk, not from batchSize, so a short batch shows up as missing lines.
        const lines = scheduledLines > 0 ? frame.content.split('\n').length - 1 : 0;
        if (scheduledLines > 0) emittedLines += batchSize;
        totalBytesGenerated += frame.content.length;
        // xterm runs this once it has parsed the chunk, so the count means "handled", not "queued".
        handleFrame(frame, () => { linesProcessed += lines; });
      };
      const linesDue = () =>
        Math.min(scheduledLines, Math.floor((elapsed * scheduledLines) / durationMs)) - emittedLines;

      if (elapsed >= durationMs) {
        if (linesDue() > 0) emit(linesDue());
        // Write callbacks run in order, so this one follows every batch above.
        terminal.write('', () => {
          if (signal.aborted) return;
          setStatus('completed');
          updateMetrics();
          publishProgress(elapsed);
          flushProgressRef.current = null;
        });
        return;
      }

      // Check if enough time has passed since last frame (throttle to target rate)
      const timeSinceLastFrame = currentTime - lastRenderTime;
      if (timeSinceLastFrame >= targetIntervalMs) {
        lastRenderTime = currentTime;

        // Generate and render frame
        const batchSize = scheduledLines > 0 ? linesDue() : 1;
        if (batchSize > 0) emit(batchSize);

        // Update progress (batch updates to reduce React overhead)
        if (frameTimesRef.current.length % 5 === 0) {
          publishProgress(elapsed);
        }
      }

      // Schedule next frame using requestAnimationFrame for proper vsync
      requestAnimationFrame(runLoop);
    };

    // Start the animation loop
    requestAnimationFrame(runLoop);
  }, [terminal, status, customConfig, selectedPreset, handleFrame, updateMetrics]);

  // Stop test
  const stopTest = useCallback(() => {
    if (abortControllerRef.current) {
      abortControllerRef.current.abort();
      abortControllerRef.current = null;
    }
    flushProgressRef.current?.();
    flushProgressRef.current = null;
    setStatus('completed');
    updateMetrics();
  }, [updateMetrics]);

  // Reset test
  const resetTest = useCallback(() => {
    stopTest();
    terminal?.clear();
    setStatus('idle');
    frameTimesRef.current = [];
    lastFrameTimeRef.current = 0;
    setProgress({ elapsed: 0, framesGenerated: 0, bytesGenerated: 0, linesProcessed: 0 });
    setRenderMetrics({
      framesRendered: 0,
      frameTimes: [],
      avgFrameTime: 0,
      p95FrameTime: 0,
      p99FrameTime: 0,
      maxFrameTime: 0,
      memoryUsage: [],
      peakMemory: 0,
      memoryGrowthRate: 0,
    });
  }, [terminal, stopTest]);

  // Export metrics as JSON
  const exportMetrics = useCallback(() => {
    const data = {
      config: customConfig || TEST_PRESETS[selectedPreset],
      renderMetrics,
      progress,
      timestamp: new Date().toISOString(),
    };

    const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `stress-test-${Date.now()}.json`;
    a.click();
    URL.revokeObjectURL(url);
  }, [customConfig, selectedPreset, renderMetrics, progress]);

  // Format bytes
  const formatBytes = (bytes: number): string => {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / 1024 / 1024).toFixed(2)} MB`;
  };

  // Format time
  const formatTime = (ms: number): string => {
    if (ms < 1000) return `${ms.toFixed(0)}ms`;
    return `${(ms / 1000).toFixed(1)}s`;
  };

  // Get status color
  const getStatusColor = (): string => {
    switch (status) {
      case 'running': return '#92400e';
      case 'completed': return '#065f46';
      case 'failed': return '#b91c1c';
      default: return '#4b5563';
    }
  };

  // Get frame time status
  const getFrameTimeStatus = (ms: number): { color: string; label: string } => {
    if (ms <= 16.67) return { color: '#065f46', label: 'Excellent (60fps)' };
    if (ms <= 33.33) return { color: '#92400e', label: 'Good (30fps)' };
    return { color: '#b91c1c', label: 'Poor (<30fps)' };
  };

  return (
    <div style={{ padding: '20px', fontFamily: 'system-ui, sans-serif', maxWidth: '1400px', margin: '0 auto' }}>
      <h1 style={{ marginBottom: '10px' }}>Terminal Streaming Stress Test</h1>
      <p style={{ color: vars.color.textSecondary, marginBottom: '20px' }}>
        Test terminal performance under high-volume streaming conditions
      </p>

      {/* Controls */}
      <div style={{
        display: 'flex',
        gap: '20px',
        marginBottom: '20px',
        flexWrap: 'wrap',
        alignItems: 'flex-end',
      }}>
        {/* Preset selector */}
        <div>
          <label htmlFor="stress-preset-selector" style={{ display: 'block', marginBottom: '5px', fontWeight: 500 }}>
            Test Preset
          </label>
          <select
            id="stress-preset-selector"
            value={selectedPreset}
            onChange={(e) => setSelectedPreset(e.target.value as PresetKey)}
            disabled={status === 'running'}
            data-testid="preset-selector"
            style={{
              padding: '8px 12px',
              borderRadius: '6px',
              border: '1px solid #d1d5db',
              minWidth: '200px',
            }}
          >
            <optgroup label="ASCII Video">
              <option value="ASCII_30FPS">ASCII Video @ 30 FPS</option>
              <option value="ASCII_60FPS">ASCII Video @ 60 FPS (Matrix Rain)</option>
            </optgroup>
            <optgroup label="Log Flood">
              <option value="LOG_1K">Log Flood @ 1K lines/sec</option>
              <option value="LOG_5K">Log Flood @ 5K lines/sec</option>
              <option value="LOG_10K">Log Flood @ 10K lines/sec</option>
            </optgroup>
            <optgroup label="Color Stress">
              <option value="COLOR_RAINBOW">Rainbow Gradient</option>
            </optgroup>
            <optgroup label="Large Payload">
              <option value="PAYLOAD_100KB">Large Payload (100KB)</option>
              <option value="PAYLOAD_1MB">Large Payload (1MB)</option>
            </optgroup>
          </select>
        </div>

        {/* Action buttons: dev-only stress-test harness, not user-facing product UI (analytics-exempt per button). */}
        <div style={{ display: 'flex', gap: '10px' }}>
          <button
            onClick={startTest}
            disabled={status === 'running'}
            data-testid="start-test"
            style={{
              padding: '8px 16px',
              borderRadius: '6px',
              border: 'none',
              background: status === 'running' ? '#9ca3af' : '#065f46',
              color: 'white',
              fontWeight: 500,
              cursor: status === 'running' ? 'not-allowed' : 'pointer',
            }}
          >
            {/* analytics-exempt */}
            {status === 'running' ? 'Running...' : 'Start Test'}
          </button>
          <button
            onClick={stopTest}
            disabled={status !== 'running'}
            data-testid="stop-test"
            style={{
              padding: '8px 16px',
              borderRadius: '6px',
              border: 'none',
              background: status !== 'running' ? '#9ca3af' : '#b91c1c',
              color: 'white',
              fontWeight: 500,
              cursor: status !== 'running' ? 'not-allowed' : 'pointer',
            }}
          >
            {/* analytics-exempt */}
            Stop
          </button>
          <button
            onClick={resetTest}
            data-testid="reset-test"
            style={{
              padding: '8px 16px',
              borderRadius: '6px',
              border: '1px solid #d1d5db',
              background: 'white',
              fontWeight: 500,
              cursor: 'pointer',
            }}
          >
            {/* analytics-exempt */}
            Reset
          </button>
          <button
            onClick={exportMetrics}
            disabled={renderMetrics.framesRendered === 0}
            data-testid="export-metrics"
            style={{
              padding: '8px 16px',
              borderRadius: '6px',
              border: '1px solid #d1d5db',
              background: renderMetrics.framesRendered === 0 ? '#f3f4f6' : 'white',
              fontWeight: 500,
              cursor: renderMetrics.framesRendered === 0 ? 'not-allowed' : 'pointer',
            }}
          >
            {/* analytics-exempt */}
            Export JSON
          </button>
        </div>
      </div>

      {/* Layout: Metrics and Terminal side by side */}
      <div style={{ display: 'grid', gridTemplateColumns: '350px minmax(0, 1fr)', gap: '20px' }}>
        {/* Metrics Panel */}
        <div
          data-testid="metrics-panel"
          style={{
            background: '#f9fafb',
            color: '#111827',
            borderRadius: '8px',
            padding: '16px',
            border: '1px solid #e5e7eb',
          }}
        >
          <h3 style={{ margin: '0 0 16px 0', display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
            Performance Metrics
            <span
              data-testid="test-status"
              style={{
                fontSize: '12px',
                padding: '2px 8px',
                borderRadius: '9999px',
                background: getStatusColor(),
                color: 'white',
                textTransform: 'capitalize',
              }}
            >
              {status}
            </span>
            <span
              data-testid="renderer-type"
              style={{
                fontSize: '12px',
                padding: '2px 8px',
                borderRadius: '9999px',
                background: rendererType === 'webgl' ? '#065f46' : rendererType === 'canvas' ? '#92400e' : '#4b5563',
                color: 'white',
                textTransform: 'uppercase',
              }}
            >
              {rendererType}
            </span>
          </h3>

          {/* Progress */}
          <div style={{ marginBottom: '16px' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '4px' }}>
              <span>Progress</span>
              <span data-testid="progress-elapsed">{formatTime(progress.elapsed)}</span>
            </div>
            <div style={{
              height: '4px',
              background: '#e5e7eb',
              borderRadius: '2px',
              overflow: 'hidden',
            }}>
              <div
                style={{
                  height: '100%',
                  width: `${Math.min(100, (progress.elapsed / ((customConfig || TEST_PRESETS[selectedPreset]).duration * 1000)) * 100)}%`,
                  background: '#065f46',
                  transition: 'width 0.1s',
                }}
              />
            </div>
          </div>

          {/* Frame metrics */}
          <div style={{ display: 'grid', gap: '12px' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>Frames Rendered</span>
              <span data-testid="frames-rendered" style={{ fontWeight: 600 }}>
                {renderMetrics.framesRendered.toLocaleString()}
              </span>
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>Bytes Generated</span>
              <span data-testid="bytes-generated" style={{ fontWeight: 600 }}>
                {formatBytes(progress.bytesGenerated)}
              </span>
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>Log Lines Processed</span>
              <span data-testid="lines-processed" style={{ fontWeight: 600 }}>
                {progress.linesProcessed}
              </span>
            </div>

            <hr style={{ border: 'none', borderTop: '1px solid #e5e7eb', margin: '4px 0' }} />

            <div>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '4px' }}>
                <span>Avg Frame Time</span>
                <span
                  data-testid="avg-frame-time"
                  style={{
                    fontWeight: 600,
                    color: getFrameTimeStatus(renderMetrics.avgFrameTime).color,
                  }}
                >
                  {renderMetrics.avgFrameTime.toFixed(2)}ms
                </span>
              </div>
              <div style={{ fontSize: '12px', color: '#4b5563' }}>
                {getFrameTimeStatus(renderMetrics.avgFrameTime).label}
              </div>
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>P95 Frame Time</span>
              <span data-testid="p95-frame-time" style={{ fontWeight: 600 }}>
                {renderMetrics.p95FrameTime.toFixed(2)}ms
              </span>
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>P99 Frame Time</span>
              <span data-testid="p99-frame-time" style={{ fontWeight: 600 }}>
                {renderMetrics.p99FrameTime.toFixed(2)}ms
              </span>
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>Max Frame Time</span>
              <span
                data-testid="max-frame-time"
                style={{
                  fontWeight: 600,
                  color: renderMetrics.maxFrameTime > 100 ? '#b91c1c' : 'inherit',
                }}
              >
                {renderMetrics.maxFrameTime.toFixed(2)}ms
              </span>
            </div>

            <hr style={{ border: 'none', borderTop: '1px solid #e5e7eb', margin: '4px 0' }} />

            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>Peak Memory</span>
              <span data-testid="peak-memory" style={{ fontWeight: 600 }}>
                {formatBytes(renderMetrics.peakMemory)}
              </span>
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>Memory Growth</span>
              <span
                data-testid="memory-growth"
                style={{
                  fontWeight: 600,
                  color: renderMetrics.memoryGrowthRate > 1024 * 1024 ? '#b91c1c' : 'inherit',
                }}
              >
                {formatBytes(Math.abs(renderMetrics.memoryGrowthRate))}/s
              </span>
            </div>
          </div>

          {/* Test info */}
          <div style={{
            marginTop: '16px',
            padding: '12px',
            background: '#fff',
            color: '#111827',
            borderRadius: '6px',
            border: '1px solid #e5e7eb',
            fontSize: '12px',
          }}>
            <div style={{ fontWeight: 600, marginBottom: '8px' }}>Current Test Config</div>
            <div style={{ color: '#4b5563' }}>
              <div>Type: {(customConfig || TEST_PRESETS[selectedPreset]).type}</div>
              <div>Rate: {(customConfig || TEST_PRESETS[selectedPreset]).rate}/sec</div>
              <div>Duration: {(customConfig || TEST_PRESETS[selectedPreset]).duration}s</div>
            </div>
          </div>
        </div>

        {/* Terminal */}
        <div
          data-testid="terminal-container"
          style={{
            border: '1px solid #374151',
            borderRadius: '8px',
            background: '#1e1e1e',
            padding: '8px',
          }}
        >
          {/* FitAddon sizes rows from this box: a padded or content-sized one grows by a row on every fit. */}
          <div ref={terminalRef} style={{ height: '500px', overflow: 'hidden' }} />
        </div>
      </div>

      {/* Test expectations */}
      <div style={{
        marginTop: '20px',
        padding: '16px',
        background: '#eff6ff',
        color: '#1f2937',
        borderRadius: '8px',
        border: '1px solid #bfdbfe',
      }}>
        <h4 style={{ margin: '0 0 8px 0', color: '#1e40af' }}>Expected Performance Targets</h4>
        <ul style={{ margin: 0, paddingLeft: '20px', color: '#1e40af' }}>
          <li>Frame time should be &le;16.67ms (60fps) for ASCII video tests</li>
          <li>Frame time should be &le;33.33ms (30fps) for log flood tests</li>
          <li>Memory growth should be &lt;1MB/sec (no memory leaks)</li>
          <li>No dropped frames during normal operation</li>
        </ul>
      </div>
    </div>
  );
}
