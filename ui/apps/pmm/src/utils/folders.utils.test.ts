import { getFolderPaths } from './folders.utils';

describe('getFolderPaths', () => {
  it('titles nested folders by their path, sorted', () => {
    expect(
      getFolderPaths([
        {
          id: 3,
          uid: 'c',
          title: 'Disk',
          folderUid: 'b',
          folderTitle: 'MySQL',
        },
        { id: 1, uid: 'a', title: 'OS' },
        { id: 2, uid: 'b', title: 'MySQL', folderUid: 'a', folderTitle: 'OS' },
        { id: 4, uid: 'd', title: 'Alerts' },
      ])
    ).toEqual([
      { id: 4, uid: 'd', title: 'Alerts' },
      { id: 1, uid: 'a', title: 'OS' },
      { id: 2, uid: 'b', title: 'OS / MySQL' },
      { id: 3, uid: 'c', title: 'OS / MySQL / Disk' },
    ]);
  });

  it('falls back to the parent title when the parent is not listed', () => {
    expect(
      getFolderPaths([
        { id: 2, uid: 'b', title: 'MySQL', folderUid: 'a', folderTitle: 'OS' },
      ])
    ).toEqual([{ id: 2, uid: 'b', title: 'OS / MySQL' }]);
  });
});
