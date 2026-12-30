import React, { useCallback, useState } from 'react';
import { type ActiveSessionInit, HomeView } from './components/HomeView';
import { JoinGate } from './components/JoinGate';
import { RoomView } from './components/RoomView';
import { scrubAddressBarToRoot } from './privacy/guards';

type AppRoute =
  | { view: 'home'; notice: string | null }
  | { view: 'join'; roomId: string; urlSecret: string }
  | { view: 'room'; session: ActiveSessionInit };

function detectInitialRoute(): AppRoute {
  const match = window.location.pathname.match(/^\/r\/([A-Za-z0-9_-]{16,64})$/);
  if (match) {
    const urlSecret = window.location.hash.replace(/^#/, '');
    return { view: 'join', roomId: match[1], urlSecret };
  }
  return { view: 'home', notice: null };
}

export const App: React.FC = () => {
  const [route, setRoute] = useState<AppRoute>(detectInitialRoute);

  const handleEnterRoom = useCallback((session: ActiveSessionInit) => {
    setRoute({ view: 'room', session });
  }, []);

  const handleOpenInvite = useCallback((roomId: string, urlSecret: string) => {
    setRoute({ view: 'join', roomId, urlSecret });
  }, []);

  const handleGoHome = useCallback((notice: string | null = null) => {
    scrubAddressBarToRoot();
    setRoute({ view: 'home', notice });
  }, []);

  if (route.view === 'room') {
    return (
      <RoomView
        session={route.session}
        onPanicExit={(reason) => handleGoHome(reason)}
      />
    );
  }

  if (route.view === 'join') {
    return (
      <JoinGate
        roomId={route.roomId}
        urlSecret={route.urlSecret}
        onEnterRoom={handleEnterRoom}
        onGoHome={() => handleGoHome(null)}
      />
    );
  }

  return (
    <HomeView
      bannerNotice={route.notice}
      onEnterRoom={handleEnterRoom}
      onOpenInviteLink={handleOpenInvite}
    />
  );
};
