<script lang="ts">
  import { modalTrap } from '../actions/modalTrap';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();
  const version = __APP_VERSION__;
</script>

<div
  use:modalTrap={{ onClose }}
  role="dialog"
  aria-modal="true"
  aria-labelledby="about-modal-title"
  class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
>
  <div
    class="relative flex w-full max-w-sm flex-col items-center rounded-xl border px-6 py-6 text-center shadow-2xl space-y-3 text-xs"
    style="background: var(--wl-surface); border-color: var(--wl-border); color: var(--wl-text);"
  >
    <button
      type="button"
      data-autofocus
      onclick={onClose}
      class="absolute top-3 right-3 inline-flex min-h-6 min-w-6 items-center justify-center rounded text-sm hover:opacity-80"
      style="color: var(--wl-text-muted);"
      aria-label="Close about"
    >
      ×
    </button>
    <img
      src="/icon.png"
      alt="Wordlawn icon"
      data-testid="about-icon"
      class="h-16 w-16 object-contain"
    />
    <div>
      <h2 id="about-modal-title" class="text-lg font-bold tracking-wide">Wordlawn</h2>
      <p class="mt-0.5 font-mono text-xs font-medium" style="color: var(--wl-accent);">
        Version {version}
      </p>
    </div>
    <p style="color: var(--wl-text-muted);">
      High-speed relational wordplay, anagram, and multi-word dictionary pattern-matching suite powered by Pure Go, `.wld` multi-index DAFSAs, Wails v3, and Svelte 5.
    </p>
    <div class="pt-1">
      <button
        type="button"
        onclick={onClose}
        class="rounded px-4 py-1.5 font-semibold"
        style="background: var(--wl-accent); color: var(--wl-accent-fg);"
      >
        Close
      </button>
    </div>
  </div>
</div>
