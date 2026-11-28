<script lang="ts">
  import { modalTrap } from '../actions/modalTrap';

  interface Props {
    onUseExample: (query: string) => void;
    onClose: () => void;
  }

  let { onUseExample, onClose }: Props = $props();

  const examples = [
    { label: 'Prefix addition', query: 'X, upX', sample: 'held / upheld' },
    { label: 'Anagram + prefix (non-trivial)', query: 'X, p<X> & !pX', sample: 'stray / pastry' },
    { label: 'Cross-dict transaddition', query: 'states::X, core::<1X>', sample: 'Idaho / hairdo [1=r]' },
    { label: 'Multi-step chain', query: 'A, B: <pA>, ~B', sample: 'star / parts / strap' },
    { label: 'Behead & curtail', query: '1X2, X', sample: 'spark / par [1=s, 2=k]' },
    { label: 'Cryptic container', query: 'AB, Y, AYB', sample: 'cat / he / cheat' },
    { label: '4-word re-segmentation', query: 'AX, Y, A, XY', sample: 'superb / owl / super / bowl' },
    { label: 'Orthographic spoonerisms', query: '(A:#+)(X:@.*), (B:#+)(Y:@.*), BX, AY; A < B', sample: 'blushing / crow / crushing / blow' },
    { label: 'Caesar-shift pairs', query: 'X: .{5,}, Y: $rot(X); X < Y', sample: 'cheer / jolly [rot=7]' },
    { label: 'Alternating-letter split', query: 'X: .{3,}, Y: .{3,}, $alt(X, Y)', sample: 'shoe / cold / schooled' },
    { label: 'Shared letter bank', query: 'X: .{5,}, Y: $bank(X); len(X) < len(Y)', sample: 'desert / stressed' },
    { label: 'Multi-word fodder anagram', query: 'X, Y, Z; <XYZ> = clinteastwood, X <= Y, Y <= Z', sample: 'action / old / west' },
    { label: 'Phrase letter bank', query: '$phrase($bank(aehimnprsw))', sample: 'new hampshire' }
  ];
</script>

<div
  use:modalTrap={{ onClose }}
  role="dialog"
  aria-modal="true"
  aria-labelledby="syntax-modal-title"
  class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
>
  <div
    class="flex max-h-[85vh] w-full max-w-2xl flex-col rounded-lg border shadow-xl"
    style="background: var(--wl-surface); border-color: var(--wl-border); color: var(--wl-text);"
  >
    <div class="flex items-center justify-between border-b px-4 py-3" style="border-color: var(--wl-border-subtle);">
      <h2 id="syntax-modal-title" class="text-sm font-semibold">Wordlawn Pattern Syntax & Cookbook (F1)</h2>
      <button type="button" data-autofocus onclick={onClose} class="rounded px-2 py-0.5 text-sm" aria-label="Close syntax reference">×</button>
    </div>

    <div class="flex-1 overflow-y-auto p-4 space-y-3 text-xs">
      <p style="color: var(--wl-text-muted);">
        Lowercase <code>a-z</code> are literals; <code>.</code> is any letter; <code>@</code>/<code>#</code> are vowel/consonant;
        <code>* + ? &#123;m,n&#125;</code> are regex quantifiers; <code>0-9</code> are 1-letter variables; <code>A-Z</code> are span variables;
        <code>&lt;...&gt;</code> anagrams; <code>~</code> reverses; <code>,</code> separates word slots; <code>;</code> adds side constraints.
      </p>

      <div class="divide-y rounded border" style="border-color: var(--wl-border-subtle);">
        {#each examples as ex (ex.query)}
          <div class="flex items-center justify-between gap-2 px-3 py-2">
            <div class="min-w-0">
              <div class="font-medium">{ex.label}</div>
              <div class="font-mono" style="color: var(--wl-accent);">{ex.query}</div>
              <div style="color: var(--wl-text-muted);">→ {ex.sample}</div>
            </div>
            <button
              type="button"
              onclick={() => {
                onUseExample(ex.query);
                onClose();
              }}
              class="shrink-0 rounded border px-2 py-1"
              style="border-color: var(--wl-border);"
            >
              Try
            </button>
          </div>
        {/each}
      </div>
    </div>
  </div>
</div>
