/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import {
  type PropsWithChildren,
  type ReactNode,
  createContext,
  useContext,
  useMemo,
  useState,
} from 'react';
import { Link as RouterLink } from 'react-router-dom';
import Box from '@mui/material/Box';
import Breadcrumbs from '@mui/material/Breadcrumbs';
import Link from '@mui/material/Link';
import Portal from '@mui/material/Portal';
import Typography from '@mui/material/Typography';
import KeyboardArrowRightIcon from '@mui/icons-material/KeyboardArrowRight';
import { useOmBase } from '../useOmBase';

const Crumbs = {
  label: 'Breadcrumb',
  operations: 'Operations',
};

/** A host page leading to Operations, such as its sidebar's Home page and MongoDB entries. */
export interface OmCrumb {
  label: string;
  to: string;
  /** Shown instead of the label, which then names the link. */
  icon?: ReactNode;
}

const NO_CRUMBS: OmCrumb[] = [];

const BreadcrumbBar = createContext<{
  bar: HTMLElement | null;
  setBar: (bar: HTMLElement | null) => void;
  root: OmCrumb[];
} | null>(null);

/**
 * Lets a page put its breadcrumb in the {@link OmBreadcrumbBar} its host renders, after
 * the host's `root` crumbs.
 */
export const OmBreadcrumbProvider = ({
  root = NO_CRUMBS,
  children,
}: PropsWithChildren<{ root?: OmCrumb[] }>) => {
  const [bar, setBar] = useState<HTMLElement | null>(null);
  const value = useMemo(() => ({ bar, setBar, root }), [bar, root]);
  return (
    <BreadcrumbBar.Provider value={value}>{children}</BreadcrumbBar.Provider>
  );
};

/** The strip at the top of the page that holds the breadcrumb, as Grafana's top bar does. */
export const OmBreadcrumbBar = () => {
  const context = useContext(BreadcrumbBar);
  return (
    <Box
      ref={context?.setBar}
      data-testid="om-breadcrumb-bar"
      sx={{
        pb: 1.5,
        borderBottom: 1,
        borderColor: 'divider',
        '&:empty': { display: 'none' },
      }}
    />
  );
};

const crumbLink = {
  component: RouterLink,
  color: 'text.primary',
  underline: 'hover',
  variant: 'body2',
} as const;

/**
 * The host's crumbs › Operations › the parent pages, if any › the current page, in the
 * host's breadcrumb bar when there is one, else in place.
 */
export const OmBreadcrumbs = ({
  parents = NO_CRUMBS,
  current,
}: {
  parents?: OmCrumb[];
  current: ReactNode;
}) => {
  const omBase = useOmBase();
  const context = useContext(BreadcrumbBar);
  const bar = context?.bar;
  const breadcrumbs = (
    <Breadcrumbs
      aria-label={Crumbs.label}
      separator={
        <KeyboardArrowRightIcon
          fontSize="small"
          sx={{ color: 'text.secondary' }}
        />
      }
      data-testid="om-breadcrumbs"
    >
      {(context?.root ?? NO_CRUMBS).map(({ label, to, icon }) => (
        <Link
          key={to}
          {...crumbLink}
          to={to}
          aria-label={icon ? label : undefined}
          sx={icon ? { display: 'flex' } : undefined}
        >
          {icon ?? label}
        </Link>
      ))}
      <Link {...crumbLink} to={omBase}>
        {Crumbs.operations}
      </Link>
      {parents.map(({ label, to }) => (
        <Link key={to} {...crumbLink} to={to}>
          {label}
        </Link>
      ))}
      {typeof current === 'string' ? (
        <Typography variant="body2" color="text.secondary" aria-current="page">
          {current}
        </Typography>
      ) : (
        current
      )}
    </Breadcrumbs>
  );
  return bar ? <Portal container={bar}>{breadcrumbs}</Portal> : breadcrumbs;
};
