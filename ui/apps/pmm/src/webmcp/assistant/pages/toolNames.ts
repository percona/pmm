export const CREATE_PAGE_TOOL = 'pmm_ui_create_page';
export const EDIT_PAGE_TOOL = 'pmm_ui_edit_page';

const PAGE_TOOLS = [CREATE_PAGE_TOOL, EDIT_PAGE_TOOL];

export const isPageTool = (name: string) => PAGE_TOOLS.includes(name);
