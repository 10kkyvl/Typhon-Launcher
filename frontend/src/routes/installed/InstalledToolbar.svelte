<script lang="ts">
  import { ChevronDown, LayoutGrid, List, Plus, RefreshCw } from '@lucide/svelte';
  import Button from '../../lib/components/Button.svelte';
  import Chip from '../../lib/components/Chip.svelte';
  import DropdownMenu from '../../lib/components/DropdownMenu.svelte';
  import SearchInput from '../../lib/components/SearchInput.svelte';
  import SegmentedControl from '../../lib/components/SegmentedControl.svelte';
  import { scanning } from '../../lib/stores/discovery';
  import { installedView } from '../../lib/stores/ui';
  import { msg } from '../../lib/i18n';
  import type { Sort } from './installedGame';

  // The header's controls: the search and the sorting (the page's, bound), the view switch, the scan
  // and the two ways to add a game by hand.
  let {
    search = $bindable(),
    sort = $bindable(),
    showActions = true,
    scanLabel,
    onfind,
    onaddimage,
    onaddgame,
  }: {
    search: string;
    sort: Sort;
    showActions?: boolean;
    scanLabel: string;
    onfind: () => void;
    onaddimage: () => void;
    onaddgame: () => void;
  } = $props();

  const sortLabels: Record<Sort, string> = {
    recent: msg('games.recentLabel'),
    alpha: msg('games.sortAlpha'),
    size: msg('games.sortSize'),
  };
</script>

<div class="toolbar">
  <div class="find">
    <div class="search-wrap">
      <SearchInput bind:value={search} label={msg('games.installedSearchPlaceholder')} placeholder={msg('games.installedSearchPlaceholder')} />
    </div>
    <DropdownMenu
      items={(['recent', 'alpha', 'size'] as const).map((id) => ({ id, label: sortLabels[id], checked: sort === id }))}
      onselect={(id) => (sort = id as Sort)}
    >
      {#snippet trigger({ props })}
        <Chip {...props}>
          {msg('games.installedSortByLabel', { sort: sortLabels[sort] })}
          <ChevronDown size="1.4rem" strokeWidth={1.8} />
        </Chip>
      {/snippet}
    </DropdownMenu>
    <SegmentedControl
      label={msg('games.viewLabel')}
      bind:value={$installedView}
      options={[
        { id: 'grid', label: msg('games.viewGrid') },
        { id: 'list', label: msg('games.viewList') },
      ]}
    >
      {#snippet item(option)}
        {#if option.id === 'grid'}
          <LayoutGrid size="1.6rem" strokeWidth={1.8} />
        {:else}
          <List size="1.6rem" strokeWidth={1.8} />
        {/if}
      {/snippet}
    </SegmentedControl>
  </div>
  {#if showActions}
    <div class="add">
      <Button onclick={onfind} busy={$scanning}>
        {#if !$scanning}<RefreshCw size="1.5rem" strokeWidth={2} />{/if}
        {$scanning ? scanLabel : msg('games.installedFindGames')}
      </Button>
      <Button onclick={onaddimage}>
        <Plus size="1.5rem" strokeWidth={2} />
        {msg('emul.addButton')}
      </Button>
      <Button variant="primary" onclick={onaddgame}>
        <Plus size="1.5rem" strokeWidth={2} />
        {msg('games.installedAddGameButton')}
      </Button>
    </div>
  {/if}
</div>

<style>
  .toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  /* The search takes the line's spare room; on a line too short for the group it narrows, the group never wraps. */
  .find {
    display: flex;
    flex: 1 1 auto;
    align-items: center;
    gap: var(--space-2);
  }

  .search-wrap {
    flex: 1 1 auto;
    width: 26rem;
    min-width: 20rem;
  }

  .add {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    margin-inline-start: auto;
  }
</style>
