(() => {
  'use strict';
  const byId = (root, id) => root.querySelector(`#${id}`);
  let returnFocusID = '';
  const selectedFrom = () => new URL(window.location.href).searchParams.getAll('selected');
  const setSelected = (root, tokens) => {
    const unique = [...new Set(tokens)].slice(0, 100);
    const form = root.querySelector('[data-selection-form]');
    if (form) {
      form.querySelectorAll('[data-selected-hidden]').forEach(node => node.remove());
      for (const token of unique) {
        const input = document.createElement('input');
        input.type = 'hidden'; input.name = 'selected'; input.value = token; input.dataset.selectedHidden = '';
        form.append(input);
      }
      const button = form.querySelector('button[type=submit]');
      if (button) { button.disabled = unique.length === 0; button.textContent = `Delete selected (${unique.length})`; }
    }
    const url = new URL(window.location.href);
    url.searchParams.delete('selected');
    for (const token of unique) url.searchParams.append('selected', token);
    window.history.replaceState(window.history.state, '', url);
  };
  const toggleSelection = (root, checkbox) => {
    const current = new Set(selectedFrom());
    const token = checkbox.value;
    if (checkbox.checked) current.add(token); else current.delete(token);
    if (current.size > 100) { checkbox.checked = false; root.dispatchEvent(new CustomEvent('dd:notice', {detail: 'Select up to 100 records.'})); return; }
    checkbox.closest('tr')?.classList.toggle('is-selected', checkbox.checked);
    setSelected(root, [...current]);
    const pageBox = root.querySelector('[data-select-page]');
    const pageChecks = [...root.querySelectorAll('[data-record-select]')];
    if (pageBox) { pageBox.checked = pageChecks.length > 0 && pageChecks.every(item => item.checked); pageBox.indeterminate = pageChecks.some(item => item.checked) && !pageBox.checked; }
  };
  const syncRelationTokens = (relation) => {
    const list = relation.matches?.('[data-relationship-options]') ? relation : relation.querySelector('[data-relationship-options]');
    if (!list) return;
    const wrapper=list.closest('.dd-relation')||relation;
    const visible = [...list.querySelectorAll('[data-relation-token]')];
    const checked = new Set([...list.querySelectorAll('[data-rel-selected]')].map(node => node.value));
    for (const box of visible) { if (box.checked) checked.add(box.value); else checked.delete(box.value); }
    list.querySelectorAll('[data-rel-selected]').forEach(node => node.remove());
    for (const token of checked) {
      const input=document.createElement('input');input.type='hidden';input.name=list.dataset.inputName;input.value=token;input.dataset.relSelected='';list.append(input);
    }
    const state = wrapper.querySelector('[data-relation-state]');
    if (state && state.value === 'keep') state.value = 'set';
  };
  const init = (root) => {
    if (root.dataset.ddReady) return;
    root.dataset.ddReady = 'true';
    const search = root.querySelector('[data-model-search]');
    search?.addEventListener('input', () => {
      const term = search.value.trim().toLocaleLowerCase();
      root.querySelectorAll('[data-model-link]').forEach(link => { link.hidden = !link.textContent.toLocaleLowerCase().includes(term); });
      root.querySelectorAll('[data-model-group]').forEach(group => { group.hidden = ![...group.querySelectorAll('[data-model-link]')].some(link => !link.hidden); });
    });
    root.querySelector('[data-filter-toggle]')?.addEventListener('click', event => {
      event.preventDefault(); const panel=byId(root,'dd-filter-panel');if(!panel)return;panel.hidden=!panel.hidden;event.currentTarget.setAttribute('aria-expanded',String(!panel.hidden));
    });
    root.querySelector('[data-filter-submit]')?.addEventListener('click', event => {
      event.preventDefault();const form=event.currentTarget.closest('form');const field=form?.querySelector('[data-filter-field]')?.value;const value=form?.querySelector('[name=filter_value]')?.value??'';const op=form?.querySelector('[name=filter_op]')?.value??'eq';if(!field||!value)return;
      const url=new URL(window.location.href);url.searchParams.delete('selected');url.searchParams.set('page','1');url.searchParams.set(`filter.${field}.${op}`,value);window.htmx?.ajax('GET',url.toString(),{target:'#dashboard-workspace',swap:'outerHTML',pushUrl:url.toString()});
    });
    root.querySelectorAll('[data-per-page]').forEach(select=>select.addEventListener('change',()=>select.form?.requestSubmit()));
    root.querySelectorAll('[data-record-select]').forEach(box=>box.addEventListener('change',()=>toggleSelection(root,box)));
    const selectPage=root.querySelector('[data-select-page]');
    selectPage?.addEventListener('change',()=>{const boxes=[...root.querySelectorAll('[data-record-select]')];for(const box of boxes)box.checked=selectPage.checked;const current=new Set(selectedFrom());for(const box of boxes){if(box.checked)current.add(box.value);else current.delete(box.value);}if(current.size>100){selectPage.checked=false;boxes.forEach(box=>box.checked=false);root.dispatchEvent(new CustomEvent('dd:notice',{detail:'Select up to 100 records.'}));return;}boxes.forEach(box=>box.closest('tr')?.classList.toggle('is-selected',box.checked));setSelected(root,[...current]);});
    root.querySelectorAll('[data-relationship-options]').forEach(list=>syncRelationTokens(list.closest('[data-relation]')||root));
    root.addEventListener('change',event=>{const box=event.target.closest?.('[data-relation-token]');if(box&&root.contains(box))syncRelationTokens(box.closest('[data-relation]')||root);});
    root.querySelectorAll('[data-relation-clear]').forEach(button=>button.addEventListener('click',()=>{const relation=button.closest('[data-relation]');const state=relation?.querySelector('[data-relation-state]');if(state)state.value='clear';relation?.querySelectorAll('[data-relation-token],[name^="relation_remove."]').forEach(box=>box.checked=false);}));
    root.querySelectorAll('[data-sensitive-replace]').forEach(box=>box.addEventListener('change',()=>{const field=box.closest('.dd-sensitive-input');const input=field?.querySelector('[data-sensitive-input]');const state=field?.querySelector('[data-sensitive-state]');if(input)input.disabled=!box.checked;if(state)state.value=box.checked?'value':'keep';if(box.checked)input?.focus();}));
    root.querySelectorAll('[data-sensitive-input]').forEach(input=>{input.addEventListener('focus',()=>{if(input.disabled){input.disabled=false;input.closest('.dd-sensitive-input')?.querySelector('[data-sensitive-state]')?.setAttribute('value','value');}});input.addEventListener('input',()=>input.closest('.dd-sensitive-input')?.querySelector('[data-sensitive-state]')?.setAttribute('value','value'));});
    root.querySelectorAll('[data-field-state]').forEach(select=>select.addEventListener('change',()=>{const input=select.closest('.dd-field')?.querySelector('[data-field-input]');if(input)input.disabled=select.value==='default'||select.value==='null'||select.value==='keep';}));
    root.querySelectorAll('[data-record-form]').forEach(form=>form.addEventListener('submit',()=>{const button=form.querySelector('[data-submit]');if(button){button.disabled=true;button.classList.add('is-pending');button.setAttribute('aria-busy','true');}}));
    const dialog=root.querySelector('[data-dashboard-dialog]');
    if(dialog){const focus=new URL(window.location.href).searchParams.get('focus_id')||root.dataset.focusRestore||'';if(/^[A-Za-z0-9_-]{1,128}$/.test(focus))returnFocusID=focus;}
    if(dialog&&!dialog.open){try{dialog.showModal();}catch{}}
    if(dialog&&!dialog.dataset.cancelBound){dialog.dataset.cancelBound='true';dialog.addEventListener('cancel',event=>{event.preventDefault();const url=dialog.dataset.backUrl;if(url&&window.htmx)window.htmx.ajax('GET',url,{target:'#dashboard-workspace',swap:'outerHTML',pushUrl:url});});}
    if(dialog){requestAnimationFrame(()=>{const target=dialog.querySelector('[data-initial-focus] input:not([disabled]), [data-initial-focus] button, [data-initial-focus] a')||dialog.querySelector('input:not([disabled]), button:not([disabled]), a');target?.focus();});}
    else if(root.dataset.focusRestore){const focusID=root.dataset.focusRestore;requestAnimationFrame(()=>document.getElementById(focusID)?.focus());}
    root.addEventListener('dd:notice',event=>{const node=document.createElement('div');node.className='dd-notice dd-live-toast';node.setAttribute('role','status');node.textContent=String(event.detail||'');root.append(node);setTimeout(()=>node.remove(),3000);});
  };
  const initDocument = () => document.querySelectorAll('.lattice-data[data-data-dashboard]').forEach(init);
  document.addEventListener('DOMContentLoaded',initDocument);
  document.body?.addEventListener('htmx:afterSwap',initDocument);
  document.body?.addEventListener('htmx:configRequest',event=>{
    const root=event.detail.elt?.closest('.lattice-data');
    if(root){const current=selectedFrom();if(current.length&&!event.detail.parameters.selected)event.detail.parameters.selected=current;}
    const search=event.detail.elt?.closest('[data-relation-search]');if(!search)return;const relation=search.closest('.dd-relation');if(!relation)return;
    event.detail.parameters.relation_q=search.value;
    const list=relation.querySelector('[data-relationship-options]');const selected=[...(list?.querySelectorAll('[data-rel-selected]')||[])].map(node=>node.value);for(const box of list?.querySelectorAll('[data-relation-token]:checked')||[])selected.push(box.value);
    event.detail.parameters.relation_selected=[...new Set(selected)].slice(0,100);
  });
  document.body?.addEventListener('htmx:beforeRequest',event=>{const root=event.detail.elt?.closest?.('.lattice-data');if(root){root.setAttribute('aria-busy','true');root.dataset.loading='';}});
  document.body?.addEventListener('htmx:afterRequest',event=>{const root=event.detail.elt?.closest?.('.lattice-data');if(root){root.removeAttribute('aria-busy');delete root.dataset.loading;}});
  document.body?.addEventListener('htmx:beforeSwap',event=>{if(event.detail.target?.id==='relationship-options'&&event.detail.xhr?.status>=400){event.detail.target=document.getElementById('dashboard-workspace');event.detail.swapOverride='outerHTML';}});
  document.addEventListener('keydown',event=>{if(event.key!=='Escape')return;const dialog=event.target.closest?.('[data-dashboard-dialog]')||document.querySelector('.lattice-data [data-dashboard-dialog][open]');if(!dialog)return;event.preventDefault();event.stopImmediatePropagation();const url=dialog.dataset.backUrl;if(!url)return;const destination=new URL(url,window.location.href);if(destination.origin===window.location.origin){if(returnFocusID)destination.searchParams.set('focus_id',returnFocusID);window.location.assign(destination.toString());}});
  window.addEventListener('pageshow',()=>{const root=document.querySelector('.lattice-data[data-focus-restore]');const focusID=root?.dataset.focusRestore;if(focusID)requestAnimationFrame(()=>document.getElementById(focusID)?.focus());});
  initDocument();
})();
