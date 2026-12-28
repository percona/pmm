import BasePage from '@pages/base.page';
import { Timeouts } from '@helpers/timeouts';

export default class UsersPage extends BasePage {
  url = 'graph/admin/users';
  defaultAvatarSrc = '/graph/public/img/user_profile.png';
  gravatarSrc = /^\/graph\/avatar\/[0-9a-f]+$/;
  builders = {
    accessRoles: (username: string) =>
      this.grafanaIframe()
        .getByRole('row')
        .filter({ has: this.page.getByRole('cell', { exact: true, name: username }) })
        .getByRole('combobox', { name: 'Access Roles' }),
    avatar: (username: string) =>
      this.grafanaIframe()
        .getByRole('row')
        .filter({ has: this.grafanaIframe().getByRole('cell', { exact: true, name: username }) })
        .getByRole('img', { name: 'User avatar' }),
    option: (name: string) => this.grafanaIframe().getByRole('option', { exact: true, name }),
    userRow: (username: string) =>
      this.grafanaIframe()
        .getByRole('row')
        .filter({ has: this.page.getByRole('cell', { exact: true, name: username }) }),
  };
  buttons = {
    allUsers: this.grafanaIframe().getByTestId('data-testid all-users-tab'),
  };
  elements = {};
  inputs = {};
  messages = {};

  assignRole = async (username: string, roleTitle: string) => {
    await this.builders.accessRoles(username).click({ timeout: Timeouts.ONE_MINUTE });
    await this.builders.option(roleTitle).click();
    await this.buttons.allUsers.click({ force: true });
  };
}
