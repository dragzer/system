import React, {type ReactNode} from 'react';
import Translate, {translate} from '@docusaurus/Translate';
import PaginatorNavLink from '@theme/PaginatorNavLink';
import type {Props} from '@theme/DocPaginator';

// Sidebar doc labels are authored in Chinese in sidebars.ts; Docusaurus passes
// their raw (untranslated) title to the previous/next paginator. Translate the
// label here so English pages get English paginator titles as well.
export default function DocPaginator(props: Props): ReactNode {
  const {className, previous, next} = props;
  return (
    <nav
      className={`${className ?? ''} pagination-nav`.trim()}
      aria-label={translate({
        id: 'theme.docs.paginator.navAriaLabel',
        message: 'Docs pages',
        description: 'The ARIA label for the docs pagination',
      })}>
      {previous && (
        <PaginatorNavLink
          {...previous}
          title={translate({message: previous.title})}
          subLabel={
            <Translate
              id="theme.docs.paginator.previous"
              description="The label used to navigate to the previous doc">
              Previous
            </Translate>
          }
        />
      )}
      {next && (
        <PaginatorNavLink
          {...next}
          title={translate({message: next.title})}
          subLabel={
            <Translate
              id="theme.docs.paginator.next"
              description="The label used to navigate to the next doc">
              Next
            </Translate>
          }
          isNext
        />
      )}
    </nav>
  );
}
