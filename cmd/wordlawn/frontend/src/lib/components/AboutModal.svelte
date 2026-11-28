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
    class="w-full max-w-md rounded-lg border p-5 shadow-xl space-y-3 text-xs"
    style="background: var(--wl-surface); border-color: var(--wl-border); color: var(--wl-text);"
  >
    <div class="flex items-center justify-between">
      <h2 id="about-modal-title" class="text-base font-semibold">Wordlawn {version}</h2>
      <button type="button" data-autofocus onclick={onClose} class="rounded px-2 py-0.5 text-sm" aria-label="Close about">×</button>
    </div>
    <p style="color: var(--wl-text-muted);">
      High-speed relational wordplay, anagram, and multi-word dictionary pattern-matching suite powered by Pure Go, `.wld` multi-index DAFSAs, Wails v3, and Svelte 5.
    </p>
    <div class="flex justify-end">
      <button type="button" onclick={onClose} class="rounded px-3 py-1.5 font-semibold" style="background: var(--wl-accent); color: var(--wl-accent-fg);">
        Close
      </button>
    </div>
  </div>
</div>
